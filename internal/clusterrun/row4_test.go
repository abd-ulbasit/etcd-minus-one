package clusterrun

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

var quick = Lengths{4 * time.Minute, 4 * time.Minute, 4 * time.Minute}

func play(c Config) error {
	return Record(context.Background(), c, record.Run{ID: "r1", Part: record.PartB, Commit: "c"}, quick)
}

// A run of row 4, and its lines apart.
type played struct {
	file     record.Cluster
	requests []record.Request
	rounds   []record.Round
	steps    []record.Step
	log      []string // what the fakes were asked
	dir      string
}

func playRow4(t *testing.T) (*fakeNode, played) {
	t.Helper()
	f, c := whole(t)
	if err := play(c); err != nil {
		t.Fatal(err)
	}
	file, err := record.ReadCluster(filepath.Join(c.Dir, "cluster.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	p := played{file: file, log: f.log(), dir: c.Dir}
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
	return f, p
}

// All checks of one good run are here, because playing it takes a while.
func TestRow4(t *testing.T) {
	f, p := playRow4(t)
	t.Run("the connections", func(t *testing.T) { checkConnections(t, f) })
	t.Run("the requests", func(t *testing.T) { checkRequests(t, p) })
	t.Run("the Pods", func(t *testing.T) { checkBodies(t, f.bodies) })
	t.Run("the order", func(t *testing.T) { checkOrder(t, p) })
	t.Run("the pace of the rounds", func(t *testing.T) { checkPace(t, p) })
	t.Run("the restarts", func(t *testing.T) { checkRestarts(t, f, p) })
	t.Run("the logs and metrics", func(t *testing.T) { checkFiles(t, p) })
	t.Run("the judge", func(t *testing.T) { checkJudged(t, p) })
}

// A whole run makes over a thousand requests, one after the other. With a connection for each,
// the tests used up the local ports of a machine, and a run would open as many to the API server.
func checkConnections(t *testing.T, f *fakeNode) {
	if n := f.connections.Load(); n > 10 {
		t.Errorf("%d connections", n)
	}
}

func checkRequests(t *testing.T, p played) {
	var got []string
	for _, q := range p.requests {
		got = append(got, q.Who+" "+q.Op+" "+q.Resource+" "+q.Name+" "+q.Mark)
	}
	want := []string{"client create pods keep w1", "client create configmaps ghost w1", "client create pods reader w1",
		"client create configmaps end w1"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Both Pods run the node's image and ask for no token. reader mounts ghost, keep nothing.
func checkBodies(t *testing.T, bodies []string) {
	pause := `"automountServiceAccountToken":false,"containers":[{"image":"pause:1","imagePullPolicy":"Never","name":"pause"`
	mounted := `"volumeMounts":[{"mountPath":"/ghost","name":"ghost"}]}],"volumes":[{"configMap":{"name":"ghost"},"name":"ghost"}]`
	if len(bodies) != 4 || !strings.Contains(bodies[0], pause+"}]") || strings.Contains(bodies[0], "ghost") ||
		!strings.Contains(bodies[2], pause+","+mounted) {
		t.Errorf("bodies: %q", bodies)
	}
}

func checkOrder(t *testing.T, p played) {
	// The two creates follow each other: no list, get or reading in between.
	i := slices.Index(p.log, "api POST configmaps")
	if i < 0 || p.log[i+1] != "api POST pods" {
		t.Errorf("after the create of ghost came %q", p.log[i+1])
	}
	// keep is created first, and nothing changes for 10 seconds before ghost.
	if p.log[0] != "api POST pods" {
		t.Errorf("first came %q", p.log[0])
	}
	ghost := p.requests[1].Start
	var quietSince int64
	for _, r := range p.rounds {
		if r.Start < ghost && quietSince == 0 && len(r.Before.Pods.Items) == 1 {
			quietSince = r.Start
		}
	}
	if quietSince == 0 || ghost-quietSince < quietFor.Microseconds() {
		t.Errorf("ghost was created %d us after the first round that showed keep", ghost-quietSince)
	}
}

func checkPace(t *testing.T, p played) {
	last := p.requests[2].End
	at := slices.IndexFunc(p.rounds, func(r record.Round) bool { return r.Start > last })
	previous := p.rounds[at]
	if previous.Start-last > time.Second.Microseconds() {
		t.Errorf("the first round after the last create began %d us after it", previous.Start-last)
	}
	without, with := 0, 0
	for _, r := range p.rounds[at+1:] {
		if r.Start >= p.steps[0].Start {
			break
		}
		switch gap := r.Start - previous.End; {
		case r.Start < last+burst.Microseconds():
			without++
			if gap > 100_000 {
				t.Errorf("a pause of %d us, %d us after the last create", gap, r.Start-last)
			}
		case previous.Start >= last+burst.Microseconds():
			with++
			if apart := r.Start - previous.Start; apart < every.Microseconds() || apart > every.Microseconds()+200_000 {
				t.Errorf("two rounds %d us apart", apart)
			}
		}
		previous = r
	}
	if without < 3 || with < 40 {
		t.Errorf("%d rounds without a pause, %d with", without, with)
	}
}

func checkRestarts(t *testing.T, f *fakeNode, p played) {
	if len(p.steps) != 2 || p.steps[0].What != record.StepAPIServer || p.steps[1].What != record.StepKubelet {
		t.Fatalf("steps: %+v", p.steps)
	}
	if ended, err := os.ReadFile(filepath.Join(f.dir, "ended")); err != nil || string(ended) != "by itself\n" {
		t.Errorf("the API server ended %q, %v", ended, err)
	}
	if !slices.Contains(p.log, "crictl --timeout 10s stop -t 70 c-kube-apiserver") || !slices.Contains(p.log, "systemctl restart kubelet") {
		t.Error("a restart was not asked for as it should be")
	}
	if took := p.steps[0].Ready - p.steps[0].Start; took < 63*time.Second.Microseconds() {
		t.Errorf("ready after %d us", took)
	}
	lengths := []int64{p.requests[2].End, p.steps[0].Ready, p.steps[1].Ready}
	ends := []int64{p.steps[0].Start, p.steps[1].Start, p.rounds[len(p.rounds)-1].End}
	for i, from := range lengths {
		if long := ends[i] - from; long < 4*time.Minute.Microseconds() || long > 4*time.Minute.Microseconds()+10_000_000 {
			t.Errorf("step %d lasted %d us", i+1, long)
		}
	}
	for _, r := range p.rounds {
		for _, s := range p.steps {
			if r.End > s.Start && r.Start < s.Ready {
				t.Errorf("a round at %d falls into the restart of the %s", r.Start, s.What)
			}
		}
	}
}

func checkFiles(t *testing.T, p played) {
	for name, id := range map[string]string{"apiserver-1.log": "c-kube-apiserver", "apiserver-2.log": "c-kube-apiserver-new"} {
		got, err := os.ReadFile(filepath.Join(p.dir, name))
		want := "run r1\nI0101 10:00:00.000000       1 server.go:1] the log of " + id + "\n"
		if err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// Both logs are taken before the kubelet is restarted, while it keeps both containers.
	restart := slices.Index(p.log, "systemctl restart kubelet")
	for _, line := range []string{"crictl --timeout 10s logs c-kube-apiserver", "crictl --timeout 10s logs c-kube-apiserver-new"} {
		if i := slices.Index(p.log, line); i < 0 || i > restart {
			t.Errorf("%q is at %d, the restart of the kubelet at %d", line, i, restart)
		}
	}
	metrics, err := record.ReadMetrics(filepath.Join(p.dir, "metrics.jsonl"))
	if err != nil || len(metrics.Lines) != 1 || metrics.Lines[0].Name != "a_total" {
		t.Errorf("metrics: %+v, %v", metrics.Lines, err)
	}
}

// The judge can judge the file, and this cluster that forgets nothing gets three times yes.
func checkJudged(t *testing.T, p played) {
	// The last write is after every round, in none.
	end := p.requests[3]
	if last := p.rounds[len(p.rounds)-1]; end.Name != "end" || end.Start < last.End {
		t.Errorf("the last write %+v, the last round ended at %d", end, last.End)
	}
	var writes []cluster.Write
	for _, q := range p.requests {
		writes = append(writes, cluster.Write{Resource: q.Resource, Name: q.Name, Version: q.Version, Asked: q.Start, Confirmed: q.End})
	}
	row, _ := rows.ClusterByNumber(4)
	for i, step := range cluster.Judge(p.file, writes, row).Steps {
		for _, r := range []questions.Result{step.Confirmed, step.Runs, step.Agrees} {
			if r.Verdict != questions.Yes {
				t.Errorf("step %d: %+v", i+1, r)
			}
		}
	}
}
