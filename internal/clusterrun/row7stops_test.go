package clusterrun

// The stops of row 7: when each is, what is written of it, and what ends the run.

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

// A ghost that is Ready at once leaves the 5 seconds without a write to be kept by themselves.
func TestRow7WithGhostReadyAtOnce(t *testing.T) {
	f, p, outages, pairs := playRow7(t, "break", 0, 0)
	if len(outages) != 2 {
		t.Fatalf("%+v", outages)
	}
	checkStopsOfRow7(t, f, "break", p, outages, pairs)
}

// A write after ghost was Ready, as of the kubelet, starts the 5 seconds without writes again. They
// count from the write, not from the start of the round that saw it, and they are not much more.
func TestRow7WaitsAfterALaterWriteOfGhost(t *testing.T) {
	f, _, outages, _ := playRow7(t, "break", 0, 3_000_000)
	if f.wroteAt == 0 || len(outages) != 2 || outages[1].Start < f.wroteAt+5_000_000 ||
		outages[1].Start > f.wroteAt+8_000_000 {
		t.Errorf("ghost was written at %d, and the stops are %+v", f.wroteAt, outages)
	}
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

func checkStopsOfRow7(t *testing.T, f *fakeNode, variant string, p played, outages []record.Outage, pairs []record.Pair) {
	t.Helper()
	// The copy has count, and none of its updates.
	if update := p.requests[2]; outages[0].Ready > update.Start {
		t.Errorf("the copy is ready at %d, and the first update was asked for at %d", outages[0].Ready, update.Start)
	}
	// The writes that make ghost Ready are by the kubelet, and they too are 5 seconds before the stop.
	i := slices.IndexFunc(p.rounds, func(r record.Round) bool { return readyOnNode(r, ghost) })
	if i < 0 || outages[1].Start < p.rounds[i].End+5_000_000 {
		t.Errorf("the second stop at %d, less than 5 seconds after ghost was Ready", outages[1].Start)
	}
	what := map[string]string{"break": record.WhatPutBackOld, "twin": record.WhatPutBackNow}[variant]
	if outages[0].What != record.WhatCopy || outages[1].What != what {
		t.Errorf("the stops are called %s and %s", outages[0].What, outages[1].What)
	}
	last := []record.Request{p.requests[1], p.requests[7]}
	for i, o := range outages {
		if o.Start < last[i].End+5_000_000 {
			t.Errorf("%s at %d, the last write answered at %d", o.What, o.Start, last[i].End)
		}
		// The judge takes a write in this time for one of which nobody knows whether etcd has it.
		if o.Start >= f.etcdAt[i] {
			t.Errorf("%s is said to begin at %d, and etcd.sh was called at %d", o.What, o.Start, f.etcdAt[i])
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
	if tooOld(285*time.Second-time.Microsecond) || !tooOld(285*time.Second) {
		t.Error("the API server has to be younger than 4 minutes and 45 seconds")
	}
}
