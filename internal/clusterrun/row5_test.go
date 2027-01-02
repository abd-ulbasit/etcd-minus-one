package clusterrun

// Row 5 played whole, with a fake controller of the Deployment.

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const (
	templatePatch = `{"metadata":{"annotations":{"em1/w2":""}},"spec":{"template":{"metadata":{"annotations":{"em1/template":"w2"}}}}}`
	replicasPatch = `{"metadata":{"annotations":{"em1/w3":""}},"spec":{"replicas":2}}`
)

// held is whether the API server answers the first patch only after the second, as in a break and a
// twin, or at once, as in a clean run.
func TestRow5(t *testing.T) {
	for name, held := range map[string]bool{"answered at once": false, "the first answer is held": true} {
		t.Run(name, func(t *testing.T) { checkRow5(t, held) })
	}
}

func checkRow5(t *testing.T, held bool) {
	// The controller writes the status for 30 seconds after the create.
	var busyUntil int64
	f, apps, p := playRowWith(t, 5, func(f *fakeNode, apps *controller, config *Config) {
		waitForTheFirstPatch(apps, config)
		apps.busy = 30_000_000
		apps.began = func(at int64) { busyUntil = at + apps.busy }
		if held {
			apps.other = make(chan struct{})
		}
	})
	// The lines are in the order of the answers.
	want := []string{"create pods keep w1", "create deployments web w1", "create configmaps go w1",
		"update deployments web w2", "update deployments web w3", "create configmaps end w1"}
	if held {
		want[3], want[4] = want[4], want[3]
	}
	if got := asked(p); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	marker, first, second := p.requests[2], p.requests[3], p.requests[4]
	if held {
		first, second = second, first
	}
	// GO comes when nothing has changed for 10 seconds, the status writes included.
	if marker.Start < busyUntil+rowQuiet.Microseconds()-every.Microseconds() {
		t.Errorf("GO at %d, and the controller wrote until %d", marker.Start, busyUntil)
	}
	if slices.ContainsFunc(p.rounds, func(r record.Round) bool { return r.Start >= marker.Start && r.Start < second.End }) {
		t.Error("a round between GO and the patches")
	}
	// Half a second and a little, from the written start of the first.
	if gap := second.Start - first.Start; gap < 500_000 || gap > 600_000 {
		t.Errorf("the second patch %d us after the first", gap)
	}
	if held && second.End >= first.End {
		t.Errorf("the second patch was answered at %d, the first at %d", second.End, first.End)
	}
	// The rounds without a pause count from the answer that came last.
	answered := max(first.End, second.End)
	if !slices.ContainsFunc(p.rounds, func(r record.Round) bool {
		return r.Start > answered+2_500_000 && r.Start < answered+burst.Microseconds()
	}) {
		t.Errorf("no round late in the 3 seconds after the last answer at %d", answered)
	}
	if first.Who == second.Who {
		t.Errorf("both patches by %q", first.Who)
	}
	if !slices.Contains(f.bodies, templatePatch) || !slices.Contains(f.bodies, replicasPatch) {
		t.Errorf("the patches: %q", f.bodies)
	}
	if !slices.Equal(apps.types, []string{"application/merge-patch+json", "application/merge-patch+json"}) {
		t.Errorf("sent as %q", apps.types)
	}
	last := p.rounds[len(p.rounds)-1]
	object := last.Gets[0].Object
	if object == nil || object.Rollout == nil || object.Wanted != 2 || object.TemplateMark != "w2" ||
		!slices.Equal(object.Marks, []string{"w1", "w2", "w3"}) {
		t.Errorf("%+v", object)
	}
	judgedAllYes(t, 5, 2, apps, p)
}

// The clock of the fake makes the half second pass at once, and the second patch could then reach
// the server before the first. So that wait also lasts until the first is there.
func waitForTheFirstPatch(apps *controller, config *Config) {
	sleep := config.Sleep
	config.Sleep = func(ctx context.Context, d time.Duration) error {
		if d > apart/2 && d <= apart {
			select {
			case <-apps.arrived:
			case <-time.After(5 * time.Second):
			}
			if apps.other == nil { // answered at once, so the line of the first is there first too
				apps.inFile("w2")
			}
		}
		return sleep(ctx, d)
	}
}

// A slow machine may have the answer of a patch before it asks whether the patch was sent. It was
// sent all the same. The wait runs many times: one that can pick either would be right some times.
func TestAPatchThatIsAnsweredAtOnceWasSent(t *testing.T) {
	c := &Client{config: Config{Now: func() int64 { return 7 }}}
	for run := range 100 {
		patch := c.sendAhead(func(started func()) (record.Request, error) {
			started()
			return record.Request{Name: "web"}, nil
		})
		for len(patch.done) == 0 {
			runtime.Gosched()
		}
		if at, sent := patch.sentAt(); !sent || at != 7 {
			t.Fatalf("run %d: sent %v at %d, want sent at 7", run, sent, at)
		}
		if first := <-patch.done; first.q.Name != "web" || first.err != nil {
			t.Fatalf("run %d: the answer is %+v", run, first)
		}
	}
}

func TestAPatchThatFailedBeforeItWasSent(t *testing.T) {
	refused := errors.New("no body")
	patch := new(Client).sendAhead(func(func()) (record.Request, error) { return record.Request{}, refused })
	if at, sent := patch.sentAt(); sent {
		t.Fatalf("sent at %d, want not sent", at)
	}
	if first := <-patch.done; first.err != refused {
		t.Errorf("error %v, want %v", first.err, refused)
	}
}

// Row 5 waits for keep and for a Pod of web, both running.
func TestKeepAndWebRun(t *testing.T) {
	show := func(names ...string) record.Round {
		var r record.Round
		for _, name := range names {
			r.Node.Items = append(r.Node.Items, record.NodePod{Name: name, Containers: []record.Container{{State: record.StateRunning}}})
			r.After.Pods.Items = append(r.After.Pods.Items, record.Pod{Name: name, Phase: record.PhaseRunning, Ready: true})
		}
		return r
	}
	if !keepAndWebRun(show("keep", "web-1a")) {
		t.Error("both run, and it says no")
	}
	pending := show("keep", "web-1a")
	pending.After.Pods.Items[1].Ready = false
	for _, r := range []record.Round{show("keep"), show("web-1a"), show("keep", "other"), pending} {
		if keepAndWebRun(r) {
			t.Errorf("%+v", r.After.Pods.Items)
		}
	}
}

func TestTheRestOfTheHalfSecond(t *testing.T) {
	if got := restOfApart(1_100_000, 1_000_000); got != apart-100*time.Millisecond {
		t.Errorf("100 ms after the first patch, %s are left", got)
	}
}

// A refusal ends the run, also that of one patch alone, and so does a Deployment that is never quiet.
func TestRow5EndsAtARefusal(t *testing.T) {
	for name, c := range map[string]struct {
		says  string
		plant func(*fakeNode, *controller)
	}{
		"web":      {"create deployments web", func(_ *fakeNode, a *controller) { a.refused = "POST" }},
		"go":       {"create configmaps go", func(f *fakeNode, _ *controller) { f.life.refused = "go" }},
		"template": {"update deployments web", func(_ *fakeNode, a *controller) { a.refused = "template" }},
		"replicas": {"update deployments web", func(_ *fakeNode, a *controller) { a.refused = "replicas" }},
		"quiet":    {"waiting for keep and a Pod of web", func(_ *fakeNode, a *controller) { a.busy = time.Hour.Microseconds() }},
	} {
		f, config := whole(t)
		config.Row, _ = rows.ClusterByNumber(5)
		c.plant(f, control(f))
		if err := play(config); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: error %v", name, err)
		}
		if f.exists("ended") {
			t.Errorf("%s: the run went on to its healing", name)
		}
	}
}
