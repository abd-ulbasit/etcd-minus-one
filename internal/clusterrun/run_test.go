package clusterrun

// Runs that cannot go on, and what else a whole run has to do right.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// hurried sleeps 20 times as long as asked, for runs in which only the end matters. A round is
// real requests and processes, so fewer of them is faster.
func hurried(f *fakeNode, c Config) Config {
	// A wait that has lost its limit would go on for ever here, and a test that hangs names nothing.
	c.Sleep = func(ctx context.Context, d time.Duration) error {
		if f.time() > epoch+(2*time.Hour).Microseconds() {
			return errors.New("the client still waits after 2 hours of the fake")
		}
		return f.sleep(ctx, 20*d)
	}
	return c
}

// Whatever goes wrong with a step, the file gets no end line.
func TestARunThatCannotGoOn(t *testing.T) {
	for says, plant := range map[string]func(*fakeNode){
		"create pods keep": func(f *fakeNode) {
			f.life.creates = false // a POST is then answered 404
		},
		"waiting for keep": func(f *fakeNode) {
			f.fault = func(string, http.ResponseWriter) bool {
				f.containers()
				return false
			}
		},
		"the kubelet is not ready":   func(f *fakeNode) { f.life.unhealthy = true },
		"the apiserver is not ready": func(f *fakeNode) { f.life.away = time.Hour },
	} {
		t.Run(says, func(t *testing.T) {
			f, c := whole(t)
			plant(f)
			err := play(hurried(f, c))
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Fatalf("error %v, want %q in it", err, says)
			}
			if _, err := record.ReadCluster(filepath.Join(c.Dir, "cluster.jsonl")); err == nil {
				t.Error("the file has its end line")
			}
		})
	}
}

func TestAnAPIServerThatIsAwayForAMinute(t *testing.T) {
	f, c := whole(t)
	f.addPod("keep")
	out, file := newOut(t)
	c.Out = out
	var err error
	c.Metrics, _, err = create(t.TempDir(), "metrics.jsonl", record.MetricsFile,
		record.Run{ID: "r1", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	client, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	until := int64(epoch) + time.Minute.Microseconds()
	f.fault = func(_ string, w http.ResponseWriter) bool {
		if f.time() < until {
			panic(http.ErrAbortHandler)
		}
		return false
	}
	if err := client.roundsUntil(context.Background(), until+10_000_000); err != nil {
		t.Fatal(err)
	}
	all := readRounds(t, out, file)
	failed := 0
	for _, r := range all {
		if !r.Before.Pods.OK {
			failed++
		}
	}
	if failed < 10 || !all[len(all)-1].Before.Pods.OK {
		t.Errorf("%d of %d rounds failed", failed, len(all))
	}
}

// A run that is stopped from outside ends at once.
func TestARunThatIsCancelled(t *testing.T) {
	f, c := whole(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.fault = func(what string, _ http.ResponseWriter) bool {
		if strings.HasPrefix(what, "LIST") {
			cancel()
		}
		return false
	}
	err := Record(ctx, c, record.Run{ID: "r1", Part: record.PartB, Commit: "c"}, quick)
	if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Fatalf("error %v", err)
	}
}

// A Pod that we asked for is got in every round, also when no list and no node shows it.
func TestAPodWeAskedForIsGot(t *testing.T) {
	f := newFakeWith(t, false)
	f.life.creates = true
	w, file := newOut(t)
	c := f.client(w)
	if _, err := c.create(context.Background(), record.ResourcePods, "lost", ""); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	delete(f.pods, "lost")
	f.mu.Unlock()
	f.containers()
	f.sandboxes()
	round(t, c)
	if gets := readRounds(t, w, file)[0].Gets; len(gets) != 2 || gets[1].Name != "lost" {
		t.Errorf("gets: %+v", gets)
	}
}

// Also with nothing left to wait, a run that was stopped does not go on.
func TestSleepOfAStoppedRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	if err := sleep(ctx, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	cancel()
	for range 100 {
		if err := sleep(ctx, -time.Second); err == nil {
			t.Fatal("it went on")
		}
	}
}

// The judge wants the last round before each of our stops to have read the programs. So the client
// goes on with rounds until one does. Here the reading fails around the end of each of the two
// steps that end in a stop.
func TestAStopWaitsForARoundThatReadThePrograms(t *testing.T) {
	f, c := whole(t)
	var from [2]int64 // when the first and the second step began
	f.fault = func(what string, _ http.ResponseWriter) bool {
		if what != "LIST pods" {
			return false
		}
		f.mu.Lock()
		created := len(f.bodies)
		f.mu.Unlock()
		now, broken := f.time(), false
		for i, began := range []bool{created == 3, f.exists("ended") && !f.exists("stopped")} {
			if began && from[i] == 0 {
				from[i] = now
			}
			end := from[i] + quick.First.Microseconds()
			broken = broken || from[i] != 0 && now > end-2_000_000 && now < end+12_000_000
		}
		if broken {
			f.put("noshow", "")
		} else {
			os.Remove(filepath.Join(f.dir, "noshow"))
		}
		return false
	}
	if err := play(c); err != nil {
		t.Fatal(err)
	}
	file, err := record.ReadCluster(filepath.Join(c.Dir, "cluster.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var before []record.Round // those since the step before
	stops := 0
	for _, line := range file.Lines {
		switch l := line.(type) {
		case record.Round:
			before = append(before, l)
		case record.Step:
			stops++
			failed := slices.ContainsFunc(before, func(r record.Round) bool { return !r.Programs.OK })
			if !failed || !before[len(before)-1].Programs.OK {
				t.Errorf("before the restart of the %s: a reading failed %v, the last was ok %v",
					l.What, failed, before[len(before)-1].Programs.OK)
			}
			before = nil
		}
	}
	if stops != 2 {
		t.Errorf("%d restarts", stops)
	}
}

// If no round reads the programs, nothing is stopped and the run fails.
func TestProgramsThatAreNeverReadBeforeAStop(t *testing.T) {
	f, c := whole(t)
	f.put("noshow", "")
	err := play(hurried(f, c))
	if err == nil || !strings.Contains(err.Error(), "no round read the programs") {
		t.Fatalf("error %v", err)
	}
	if slices.ContainsFunc(f.log(), func(line string) bool { return strings.Contains(line, " stop ") }) {
		t.Error("the API server was stopped all the same")
	}
}

// Nothing may change for 10 seconds before the row begins, not even the version of a Pod.
func TestTenQuietSecondsLookAtVersions(t *testing.T) {
	f, client := restarting(t)
	f.run("keep")
	began, changed := f.time(), int64(0)
	f.fault = func(string, http.ResponseWriter) bool {
		if changed == 0 && f.time() > began+7_000_000 {
			changed = f.time()
			f.addPod("keep")
		}
		return false
	}
	if err := client.waitQuiet(context.Background(), keep); err != nil {
		t.Fatal(err)
	}
	if over := f.time(); changed == 0 || over-changed < 10_000_000 { // the 10 seconds of issue 127, for rows 1, 4 and 5
		t.Errorf("quiet %d us after the last change", over-changed)
	}
}

func TestTwoFailedListsDoNotCompareEqual(t *testing.T) {
	good := record.Asked{OK: true, Start: 1}
	for name, l := range map[string]record.Lists{
		"pods":    {Pods: record.PodList{Asked: record.Asked{Start: 5}}, Objects: record.ObjectList{Asked: good}},
		"objects": {Pods: record.PodList{Asked: record.Asked{OK: true, Start: 5}}},
	} {
		if got := view(l); got != "failed at 5" {
			t.Errorf("%s failed: %q", name, got)
		}
	}
}

func TestAPodRunsWhenItIsOursThatRuns(t *testing.T) {
	var r record.Round
	r.Node.Items = record.NodePods{{Name: "keep", Containers: []record.Container{{State: record.StateRunning}}}}
	for _, pod := range []record.Pod{{Name: "other", Phase: record.PhaseRunning, Ready: true},
		{Name: "keep", Phase: record.PhasePending, Ready: true}, {Name: "keep", Phase: record.PhaseRunning}} {
		r.After.Pods.Items = record.Pods{pod}
		if runs(r, "keep") {
			t.Errorf("with %+v in the list", pod)
		}
	}
}

// The rows build on each other: without ghost there is no reader.
func TestNoReaderWhenGhostIsRefused(t *testing.T) {
	f, c := whole(t)
	f.life.refused = "ghost"
	if err := play(c); err == nil || !strings.Contains(err.Error(), "create configmaps ghost") {
		t.Fatalf("error %v", err)
	}
	if n := count(f.log(), "api POST pods"); n != 1 {
		t.Errorf("%d Pods were asked for", n)
	}
}

// A change between the two lists of a round is in the next round's first list too, so only the
// round in which it happened can show it.
func TestTenQuietSecondsSeeAChangeInsideARound(t *testing.T) {
	f, client := restarting(t)
	f.run("keep")
	began, changed := f.time(), int64(0)
	client.config.Execute = func(ctx context.Context, o, e io.Writer, name string, args ...string) error {
		if changed == 0 && slices.Contains(args, "ps") && f.time() > began+7_000_000 {
			changed = f.time()
			f.addPod("keep")
		}
		return f.execute(ctx, o, e, name, args...)
	}
	if err := client.waitQuiet(context.Background(), keep); err != nil {
		t.Fatal(err)
	}
	// From the start of the round with the change, which is a little before it.
	if over := f.time(); changed == 0 || over-changed < (rowQuiet-time.Second).Microseconds() {
		t.Errorf("quiet %d us after the change", over-changed)
	}
}
