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
func playRow7(t *testing.T, variant string, readyAfter, writtenAgain int64) (*fakeNode, played, []record.Outage, []record.Pair) {
	t.Helper()
	var late, failing int
	f, _, p := playRowWith(t, 7, func(f *fakeNode, _ *controller, config *Config) {
		config.Variant, config.EtcdScript = variant, "etcd.sh"
		run := config.Execute
		config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
			if name == "bash" {
				f.note("bash " + strings.Join(args, " "))
				f.etcdAt = append(f.etcdAt, f.time())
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
				// The kubelet writes the status once more, some time after ghost was Ready.
				if writtenAgain > 0 && f.wroteAt == 0 && f.time() >= ghostAt+readyAfter+writtenAgain {
					// The get takes 2 seconds, so the write comes well after its round began.
					f.sleep(context.Background(), 2*time.Second)
					annotations := f.pods[ghost]["metadata"].(map[string]any)["annotations"].(map[string]string)
					f.pods[ghost], f.wroteAt = f.object("Pod", ghost, annotations), f.time()
				}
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
	f, p, outages, pairs := playRow7(t, variant, 12_000_000, 0)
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
		checkStopsOfRow7(t, f, variant, p, outages, pairs)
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
		"younger than 4m45s": func(f *fakeNode, _ *Config) {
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

// The steps build on each other: after a refusal, or a put back that failed, nothing more is done.
func TestRow7EndsAtARefusal(t *testing.T) {
	for says, plant := range map[string]func(*fakeNode, *Config){
		"create configmaps count": func(f *fakeNode, _ *Config) { f.life.refused = "count" },
		"update configmaps count": func(f *fakeNode, _ *Config) { f.life.refused = "patch count" },
		"create pods ghost":       func(f *fakeNode, _ *Config) { f.life.refused = ghost },
		// Somebody writes ghost all the time.
		"waiting for keep and ghost": func(f *fakeNode, _ *Config) {
			f.fault = func(what string, _ http.ResponseWriter) bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				if what == "LIST pods" && f.pods[ghost] != nil {
					f.pods[ghost] = f.object("Pod", ghost, map[string]string{"em1/w1": ""})
				}
				return false
			}
		},
		"stopping etcd for put-back-now": func(_ *fakeNode, c *Config) {
			run := c.Execute
			c.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
				if name == "bash" && args[1] == "put-back" {
					return io.ErrUnexpectedEOF
				}
				return run(ctx, out, said, name, args...)
			}
		},
	} {
		f, config := whole(t)
		config.Row, config.Variant, config.EtcdScript = rowNumber(t, 7), Twin, "etcd.sh"
		config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
			if name == "bash" {
				return nil
			}
			return f.execute(ctx, out, said, name, args...)
		}
		plant(f, &config)
		if err := play(config); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: error %v", says, err)
		}
		if f.exists("ended") {
			t.Errorf("%s: the run went on to its healing", says)
		}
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
