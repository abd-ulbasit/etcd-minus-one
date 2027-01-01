package clusterverdict

import (
	"reflect"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// lastRoundOf changes the last round of a step.
func (f *fixture) lastRoundOf(step int, edit func(*record.Round)) {
	before := []int64{at(f.times.apiStart), at(f.times.kubeletStart), at(f.times.end)}[step-1]
	for i := len(f.cluster) - 1; i >= 0; i-- {
		if r, ok := f.cluster[i].(record.Round); ok && r.Start < before {
			edit(&r)
			f.cluster[i] = r
			return
		}
	}
	panic("no such round")
}

// Each step has the Pods of its last round, and what the node ran then. They decide nothing.
func TestThePodsAtTheEndOfEachStep(t *testing.T) {
	t.Parallel()
	run := judged(t, 4, fired.Break, "id1", func(f *fixture) {
		// In the first step the node runs a Pod that no list has, and not the one that is listed last.
		f.lastRoundOf(1, func(r *record.Round) {
			items := slices.Clone(r.Node.Items)
			items[len(items)-1] = record.NodePod{Sandbox: "s", Name: "lost", UID: "u-lost",
				Containers: record.Containers{{Name: "pause", State: record.StateRunning}}}
			r.Node.Items = items
		})
		// In the second step nobody read what the node ran.
		f.lastRoundOf(2, noReading)
		// In the third the list failed.
		f.lastRoundOf(3, func(r *record.Round) {
			r.After.Pods = record.PodList{Asked: record.Asked{Start: r.After.Pods.Start, End: r.After.Pods.End,
				Error: "timed out"}}
		})
	})
	if len(run.Steps) != 3 {
		t.Fatalf("%q", run.Refusals)
	}
	listed := func(name string, runs bool) PodAtEnd {
		return PodAtEnd{Name: name, UID: "u-" + name + "-0", Listed: true, Phase: "Running", Ready: true, Runs: runs}
	}
	lost := PodAtEnd{Name: "lost", UID: "u-lost", Runs: true}
	unread := func(name string) PodAtEnd { return PodAtEnd{Name: name, UID: "u-" + name + "-0", Runs: true} }
	want := []Pods{
		{Items: []PodAtEnd{listed("keep", true), lost, listed("reader", false)}},
		{NodeUnread: "crictl failed", Items: []PodAtEnd{listed("keep", false), listed("reader", false)}},
		{ListUnread: "timed out", Items: []PodAtEnd{unread("keep"), unread("reader")}},
	}
	for i, step := range run.Steps {
		got := step.Pods
		if got.Round < step.From || got.Round >= step.To {
			t.Errorf("step %d: the round at %d is not in it", i+1, got.Round)
		}
		got.Round = 0
		if !reflect.DeepEqual(got, want[i]) {
			t.Errorf("step %d: %+v, want %+v", i+1, got, want[i])
		}
	}
}
