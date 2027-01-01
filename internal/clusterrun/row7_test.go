package clusterrun

// Row 7 played whole, with a fake etcd.sh that only notes what it is asked.

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// playRow7 plays a run in which ghost is Ready readyAfter microseconds after it was first asked for,
// and the first gets and lists after etcd is back fail.
func playRow7(t *testing.T, variant string, readyAfter int64) (*fakeNode, played, []record.Outage, []record.Pair) {
	t.Helper()
	var late, failing int
	f, _, p := playRowWith(t, 7, func(f *fakeNode, _ *controller, config *Config) {
		config.Variant, config.EtcdScript = variant, "etcd.sh"
		run := config.Execute
		config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
			if name == "bash" {
				f.note("bash " + strings.Join(args, " "))
				// etcd.sh itself waits a minute for etcd to end, so its limit is well above that.
				if until, _ := ctx.Deadline(); time.Until(until) < 2*time.Minute {
					t.Errorf("etcd.sh has %s", time.Until(until))
				}
				failing = 4
				return nil
			}
			return run(ctx, out, said, name, args...)
		}
		var ghostAt int64
		f.fault = func(what string, w http.ResponseWriter) bool {
			switch {
			case failing > 0 && (what == "GET pods/ghost" || what == "LIST pods"):
				failing--
				reply(w, 503, map[string]any{"kind": "Status", "message": "no"})
				return true
			case what != "GET pods/ghost":
				return false
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.pods["ghost"] == nil {
				return false
			}
			if ghostAt == 0 {
				ghostAt = f.time()
			}
			if f.time() >= ghostAt+readyAfter {
				return false
			}
			late++
			reply(w, 200, map[string]any{"kind": "Pod", "metadata": f.pods["ghost"]["metadata"],
				"status": map[string]any{"phase": "Pending"}})
			return true
		}
	})
	var outages []record.Outage
	var pairs []record.Pair
	for _, line := range p.file.Lines {
		switch l := line.(type) {
		case record.Outage:
			outages = append(outages, l)
		case record.Pair:
			pairs = append(pairs, l)
		}
	}
	if late == 0 && readyAfter > 0 {
		t.Error("ghost was Ready at once")
	}
	return f, p, outages, pairs
}

var updatesOfCount = []string{"update configmaps count w2", "update configmaps count w3", "update configmaps count w4",
	"update configmaps count w5", "update configmaps count w6"}

func wantedOfRow7() []string {
	return slices.Concat([]string{"create pods keep w1", "create configmaps count w1"}, updatesOfCount,
		[]string{"create pods ghost w1", "create configmaps end w1"})
}

func TestRow7(t *testing.T) {
	for variant, stops := range map[string][]string{
		"break": {"etcd.sh copy", "etcd.sh put-back old"},
		"twin":  {"etcd.sh copy", "etcd.sh put-back now"},
		"clean": nil,
	} {
		t.Run(variant, func(t *testing.T) { checkRow7(t, variant, stops) })
	}
}

func checkRow7(t *testing.T, variant string, stops []string) {
	f, p, outages, pairs := playRow7(t, variant, 12_000_000)
	if got := asked(p); !slices.Equal(got, wantedOfRow7()) {
		t.Fatalf("%q", got)
	}
	var ran []string
	for _, line := range f.log() {
		if rest, ok := strings.CutPrefix(line, "bash "); ok {
			ran = append(ran, rest)
		}
	}
	if !slices.Equal(ran, stops) || len(outages) != len(stops) || len(pairs) != len(stops) {
		t.Fatalf("%q, %d outages, %d pairs", ran, len(outages), len(pairs))
	}
	count, ghost := p.requests[1], p.requests[7]
	// ghost is waited for in rounds, and one more follows the first that shows it Ready.
	ready := 0
	for _, r := range p.rounds {
		if r.Start > ghost.End && (len(outages) < 2 || r.End < outages[1].Start) && readyOnNode(r, "ghost") {
			ready++
		}
	}
	if ready < 2 {
		t.Errorf("%d rounds with ghost Ready after its create", ready)
	}
	// The margin that the rule of row 7 wants: ghost is well above what the copy has.
	if from, to := number(t, count.Version), number(t, ghost.Version); to < from+6 {
		t.Errorf("count is at %d and ghost at %d", from, to)
	}
	object := p.rounds[len(p.rounds)-1].Gets[0].Object
	if object == nil || !slices.Equal(object.Marks, []string{"w1", "w2", "w3", "w4", "w5", "w6"}) {
		t.Errorf("%+v", object)
	}
	if variant != "clean" {
		checkStopsOfRow7(t, p, outages, pairs)
	}
}

// A ghost that is Ready at once leaves the 5 seconds without a write to be kept by themselves.
func TestRow7WithGhostReadyAtOnce(t *testing.T) {
	_, p, outages, pairs := playRow7(t, "break", 0)
	if len(outages) != 2 {
		t.Fatalf("%+v", outages)
	}
	checkStopsOfRow7(t, p, outages, pairs)
}

// The wait for ghost ends with one round after the first that shows it.
func TestOneMoreRoundAfterGhost(t *testing.T) {
	f := newFake(t)
	f.addPod(ghost)
	f.run(ghost)
	w, file := newOut(t)
	c := f.client(w)
	c.config.Sleep = func(context.Context, time.Duration) error { return nil }
	c.expect(ghost)
	if err := c.waitForGhost(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rounds := readRounds(t, w, file); len(rounds) != 2 || !readyOnNode(rounds[0], ghost) {
		t.Errorf("%d rounds", len(rounds))
	}
}

func checkStopsOfRow7(t *testing.T, p played, outages []record.Outage, pairs []record.Pair) {
	t.Helper()
	last := []record.Request{p.requests[1], p.requests[7]}
	for i, o := range outages {
		if o.Start < last[i].End+5_000_000 {
			t.Errorf("%s at %d, the last write answered at %d", o.What, o.Start, last[i].End)
		}
		pair := pairs[i]
		if pair.Outage != o.What || pair.Get.Name != "ghost" || pair.Get.Start < o.Start || pair.List.End > o.Ready {
			t.Errorf("%+v: %+v", o, pair)
		}
		before := -1
		for j, r := range p.rounds {
			if r.End <= o.Start {
				before = j
			}
			if r.Start < o.Ready && r.End > o.Start {
				t.Errorf("a round from %d in the stop from %d to %d", r.Start, o.Start, o.Ready)
			}
		}
		if before < 0 || !p.rounds[before].Programs.OK {
			t.Errorf("no good reading before the stop at %d", o.Start)
		}
	}
	// The healing counts from the create of ghost, our last request but for end.
	if len(p.steps) != 2 || p.steps[0].Start < p.requests[7].End+quick.First.Microseconds() {
		t.Errorf("%+v", p.steps)
	}
}

func TestWhatRow7CannotDo(t *testing.T) {
	for says, change := range map[string]func(*fakeNode, *Config){
		"etcd.sh copy": func(_ *fakeNode, c *Config) {
			run := c.Execute
			c.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
				if name == "bash" {
					return io.ErrUnexpectedEOF
				}
				return run(ctx, out, said, name, args...)
			}
		},
		"ghost is not Ready": func(f *fakeNode, _ *Config) {
			f.fault = func(what string, w http.ResponseWriter) bool {
				if what != "GET pods/ghost" {
					return false
				}
				reply(w, 404, map[string]any{"kind": "Status", "reason": "NotFound", "message": "no"})
				return true
			}
		},
		"after copy": func(f *fakeNode, c *Config) {
			f.fault = func(what string, w http.ResponseWriter) bool {
				if what != "LIST pods" || !slices.ContainsFunc(f.log(), func(l string) bool { return strings.HasPrefix(l, "bash ") }) {
					return false
				}
				reply(w, 503, map[string]any{"kind": "Status", "message": "no"})
				return true
			}
		},
		"younger than 4m0s": func(f *fakeNode, _ *Config) {
			f.born = epoch - youngest.Microseconds()
			f.containers()
		},
	} {
		t.Run(says, func(t *testing.T) {
			f, config := whole(t)
			config.Row = rowNumber(t, 7)
			f.born = epoch - 26_000_000
			f.containers()
			config.Variant, config.EtcdScript = "break", "etcd.sh"
			config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
				if name == "bash" {
					f.note("bash " + strings.Join(args, " "))
					return nil
				}
				return f.execute(ctx, out, said, name, args...)
			}
			change(f, &config)
			err := play(hurried(f, config))
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Fatalf("error %v, want %q in it", err, says)
			}
		})
	}
}

// Without the variant or the script, row 7 does not know what to do.
func TestRow7NeedsItsVariantAndScript(t *testing.T) {
	_, config := whole(t)
	config.Row = rowNumber(t, 7)
	for _, c := range [][2]string{{"", "etcd.sh"}, {"brake", "etcd.sh"}, {"break", ""}} {
		config.Variant, config.EtcdScript = c[0], c[1]
		if _, err := New(config); err == nil {
			t.Errorf("variant %q, script %q: no error", c[0], c[1])
		}
	}
}

// Without a round that read the programs before it, a stop of etcd would hide a new start of the API
// server. So etcd.sh is then not run.
func TestNoStopOfEtcdWithoutAReadingOfThePrograms(t *testing.T) {
	for runs, from := range []string{"LIST pods", "LIST pods after the copy"} {
		t.Run(from, func(t *testing.T) {
			f, config := whole(t)
			config.Row, config.Variant, config.EtcdScript = rowNumber(t, 7), "break", "etcd.sh"
			copied := 0
			config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
				if name == "bash" {
					copied++
					return nil
				}
				return f.execute(ctx, out, said, name, args...)
			}
			f.fault = func(what string, _ http.ResponseWriter) bool {
				if what == "LIST pods" && copied == runs {
					f.put("noshow", "")
				}
				return false
			}
			// Not hurried: a wait that jumps over the whole minute would not show where the client gives up.
			err := play(config)
			if err == nil || !strings.Contains(err.Error(), "no round read the programs") || copied != runs {
				t.Errorf("etcd.sh ran %d times, error %v", copied, err)
			}
		})
	}
}

func TestTheLimitsOfRow7(t *testing.T) {
	if past(61_000_000, 1_000_000, time.Minute) || !past(61_000_001, 1_000_000, time.Minute) {
		t.Error("a minute is over just after it")
	}
	if tooOld(4*time.Minute-time.Microsecond) || !tooOld(4*time.Minute) {
		t.Error("the API server has to be younger than 4 minutes")
	}
}

// ghost counts when it is ghost that the node runs and its get that shows it Ready.
func TestReadyOnNode(t *testing.T) {
	good := func() record.Round {
		var r record.Round
		r.Gets = record.Gets{{Resource: record.ResourcePods, Name: ghost, Pod: &record.Pod{Name: ghost, Ready: true}}}
		r.Node.Items = record.NodePods{{Name: ghost, Containers: []record.Container{{State: record.StateRunning}}}}
		return r
	}
	if !readyOnNode(good(), ghost) {
		t.Error("it is Ready and runs, and it says no")
	}
	for name, change := range map[string]func(*record.Round){
		"another Pod runs":   func(r *record.Round) { r.Node.Items[0].Name = "keep" },
		"nothing runs in it": func(r *record.Round) { r.Node.Items[0].Containers[0].State = record.StateExited },
		"not on the node":    func(r *record.Round) { r.Node.Items = nil },
		"not Ready":          func(r *record.Round) { r.Gets[0].Pod.Ready = false },
	} {
		r := good()
		change(&r)
		if readyOnNode(r, ghost) {
			t.Error(name)
		}
	}
}
