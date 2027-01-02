package clusterrun

// Row 1 played whole, with a fake controller of the StatefulSet.

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// playRow plays a whole run of the row against the fake and its controller.
func playRow(t *testing.T, number int, change func(*fakeNode, *controller)) (*fakeNode, *controller, played) {
	t.Helper()
	return playRowWith(t, number, func(f *fakeNode, apps *controller, _ *Config) {
		if change != nil {
			change(f, apps)
		}
	})
}

// playRowWith is playRow for a test that also changes the setup.
func playRowWith(t *testing.T, number int, change func(*fakeNode, *controller, *Config)) (*fakeNode, *controller, played) {
	t.Helper()
	f, config := whole(t)
	config.Row = rowNumber(t, number)
	f.out = filepath.Join(config.Dir, "cluster.jsonl")
	f.born = epoch - 26_000_000
	f.containers()
	apps := control(f)
	change(f, apps, &config)
	if err := play(config); err != nil {
		t.Fatal(err)
	}
	file, err := record.ReadCluster(filepath.Join(config.Dir, "cluster.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	p := played{file: file, log: f.log(), dir: config.Dir}
	for _, line := range file.Lines {
		switch l := line.(type) {
		case record.Request:
			p.requests = append(p.requests, l)
		case record.Round:
			p.rounds = append(p.rounds, l)
		case record.Step:
			p.steps = append(p.steps, l)
		}
	}
	return f, apps, p
}

func rowNumber(t *testing.T, number int) rows.ClusterRow {
	t.Helper()
	row, err := rows.ClusterByNumber(number)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// number reads a version.
func number(t *testing.T, version string) int {
	t.Helper()
	n, err := strconv.Atoi(version)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func asked(p played) []string {
	var all []string
	for _, q := range p.requests {
		all = append(all, q.Op+" "+q.Resource+" "+q.Name+" "+q.Mark)
	}
	return all
}

// judgedAllYes gives the judge the writes of our requests and of the controller. wanted is what the
// numbers of each step must want, 0 for a row without numbers.
func judgedAllYes(t *testing.T, number int, wanted int64, apps *controller, p played) {
	t.Helper()
	writes := slices.Clone(apps.writes)
	for _, q := range p.requests {
		writes = append(writes, cluster.Write{Resource: q.Resource, Name: q.Name, Version: q.Version,
			Asked: q.Start, Confirmed: q.End})
	}
	row, _ := rows.ClusterByNumber(number)
	for i, step := range cluster.Judge(p.file, writes, row).Steps {
		for _, r := range []questions.Result{step.Confirmed, step.Runs, step.Agrees} {
			if r.Verdict != questions.Yes {
				t.Errorf("step %d: %+v", i+1, r)
			}
		}
		if wanted > 0 && (step.Numbers == nil || step.Numbers.Wanted != wanted) {
			t.Errorf("step %d: numbers %+v", i+1, step.Numbers)
		}
	}
}

func TestRow1(t *testing.T) {
	// The controller is at work for 7 seconds after web-0 runs, and for 7 more once it is Ready, late.
	var busyUntil int64
	f, apps, p := playRow(t, 1, func(f *fakeNode, apps *controller) {
		apps.busy, apps.unready = 7_000_000, 20_000_000
		apps.began = func(at int64) { busyUntil = at + apps.unready }
	})
	want := []string{"create pods keep w1", "create statefulsets web w1", "create configmaps go w1",
		"update statefulsets web w2", "create configmaps end w1"}
	if got := asked(p); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	marker, update := p.requests[2], p.requests[3]
	// GO comes when web-0 has been Ready and nothing has changed for 10 seconds.
	if marker.Start < busyUntil+10_000_000 { // rows 1, 4 and 5 wait 10 seconds, as issue 127 says
		t.Errorf("GO at %d, and web-0 was not Ready before %d", marker.Start, busyUntil)
	}
	// The last write of the controller before GO, seen by a round that began a little before it.
	var wrote int64
	for _, w := range apps.writes {
		if w.Confirmed < marker.Start {
			wrote = w.Confirmed
		}
	}
	if marker.Start < wrote+9_000_000 {
		t.Errorf("GO at %d, and the controller wrote at %d", marker.Start, wrote)
	}
	between := slices.ContainsFunc(p.rounds, func(r record.Round) bool {
		return r.Start >= marker.Start && r.Start < update.Start
	})
	if between {
		t.Error("a round between GO and the patch")
	}
	// The patch sets the mark on the object and in the template, and nothing else.
	const patch = `{"metadata":{"annotations":{"em1/w2":""}},"spec":{"template":{"metadata":{"annotations":{"em1/template":"w2"}}}}}`
	if !slices.Contains(f.bodies, patch) {
		t.Errorf("the patch: %q", f.bodies[len(f.bodies)-2])
	}
	if !slices.Equal(apps.types, []string{"application/merge-patch+json"}) {
		t.Errorf("sent as %q", apps.types)
	}
	// Without a pause for the first 3 seconds: a later message has to wait behind the held one.
	if slices.ContainsFunc(f.urls, func(u string) bool { return strings.Contains(u, "resourceVersion") }) {
		t.Error("a list that is answered from the cache at once")
	}
	quick := 0
	for _, r := range p.rounds {
		if r.Start > update.End && r.Start < update.End+burst.Microseconds() {
			quick++
		}
	}
	if quick < 5 {
		t.Errorf("%d rounds in the 3 seconds after the patch", quick)
	}
	t.Run("the rounds", func(t *testing.T) {
		last := p.rounds[len(p.rounds)-1]
		object := last.Gets[0].Object
		if object == nil || !slices.Equal(object.Marks, []string{"w1", "w2"}) || object.Rollout == nil ||
			object.TemplateMark != "w2" || object.ReadyReplicas != 1 || object.UpdatedReplicas != 1 ||
			object.Generation != 2 || object.ObservedGeneration != 2 || object.Replicas != 1 {
			t.Errorf("%+v %+v", object, object.Rollout)
		}
		node := last.Node.Items
		if !slices.ContainsFunc(node, func(n record.NodePod) bool { return n.Name == "web-0" && n.Mark == "w2" }) {
			t.Errorf("%+v", node)
		}
		if len(last.After.Objects.Items) != 1 {
			t.Errorf("%+v", last.After.Objects)
		}
	})
	t.Run("the judge", func(t *testing.T) { judgedAllYes(t, 1, 1, apps, p) })
	t.Run("the create", func(t *testing.T) {
		body := f.bodies[1]
		// No Service is named: there is none, and the field may be empty.
		if strings.Contains(body, "serviceName") {
			t.Errorf("a Service is named in %s", body)
		}
		for _, part := range []string{`"replicas":1`, `"matchLabels":{"app":"web"}`,
			`"em1/template":"w1"`, `"imagePullPolicy":"Never"`, `"automountServiceAccountToken":false`} {
			if !strings.Contains(body, part) {
				t.Errorf("no %s in %s", part, body)
			}
		}
	})
}

// The rows build on each other: after a refusal nothing more is asked for.
func TestRow1EndsAtARefusal(t *testing.T) {
	for says, plant := range map[string]func(*fakeNode, *controller){
		"create statefulsets web": func(_ *fakeNode, a *controller) { a.refused = "POST" },
		"create configmaps go":    func(f *fakeNode, _ *controller) { f.life.refused = "go" },
		"update statefulsets web": func(_ *fakeNode, a *controller) { a.refused = "PATCH" },
	} {
		f, config := whole(t)
		config.Row = rowNumber(t, 1)
		plant(f, control(f))
		if err := play(config); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: error %v", says, err)
		}
		log := f.log()
		if !strings.Contains(log[len(log)-1], "api P") {
			t.Errorf("%s was refused, and the run went on to %q", says, log[len(log)-1])
		}
		if n := strings.Count(strings.Join(log, "\n"), "api PATCH "); n > 1 {
			t.Errorf("%s was refused, and %d patches were sent", says, n)
		}
	}
}
