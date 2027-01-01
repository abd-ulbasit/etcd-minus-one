package clusterverdict

import (
	"reflect"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A sandbox whose containers have all ended runs nothing. A second sandbox of the Pod does not hide it.
func TestAPodThatNoContainerRunsFor(t *testing.T) {
	sandbox := func(state string) record.NodePod {
		return record.NodePod{Name: "a", UID: "u", Containers: record.Containers{{Name: "c", State: state}}}
	}
	for name, c := range map[string]struct {
		sandboxes []record.NodePod
		runs      bool
	}{
		"exited":              {[]record.NodePod{sandbox(record.StateExited)}, false},
		"an old and a new":    {[]record.NodePod{sandbox(record.StateRunning), sandbox(record.StateExited)}, true},
		"the other way round": {[]record.NodePod{sandbox(record.StateExited), sandbox(record.StateRunning)}, true},
	} {
		round := record.Round{Node: record.NodeReading{Asked: record.Asked{OK: true}, Items: c.sandboxes},
			After: record.Lists{Pods: record.PodList{Asked: record.Asked{OK: true}}}}
		want := []PodAtEnd{{Name: "a", UID: "u", Runs: c.runs}}
		if got := podsOf(round).Items; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A round belongs to the span in which it began, and a span without a round has no Pods.
func TestTheLastRoundOfASpan(t *testing.T) {
	lines := record.Cluster{Lines: []record.ClusterLine{record.Round{Start: 10}, record.Round{Start: 30}}}
	got := []int64{lastPods(lines, 10, 20).Round, lastPods(lines, 20, 30).Round, lastPods(lines, 30, 40).Round}
	if !slices.Equal(got, []int64{10, 0, 30}) {
		t.Errorf("the rounds began at %v", got)
	}
}

// The list and the node are joined by the UID, and the Pods are in the order of their names. A list
// or a reading that failed is named.
func TestThePodsOfARound(t *testing.T) {
	running := record.Containers{{Name: "c", State: record.StateRunning}}
	round := record.Round{Start: 7,
		Node: record.NodeReading{Asked: record.Asked{Error: "no crictl"}, Items: []record.NodePod{
			{Name: "c", UID: "u3", Containers: running}, {Name: "b", UID: "u2", Containers: running},
			{Name: "b", UID: "u1"}}},
		After: record.Lists{Pods: record.PodList{Asked: record.Asked{Error: "timed out"}, Items: []record.Pod{
			{Name: "b", UID: "u2", Phase: "Running", Ready: true}, {Name: "a", UID: "u4", Phase: "Pending"}}}}}
	want := Pods{Round: 7, ListUnread: "timed out", NodeUnread: "no crictl", Items: []PodAtEnd{
		{Name: "a", UID: "u4", Listed: true, Phase: "Pending"}, {Name: "b", UID: "u1"},
		{Name: "b", UID: "u2", Listed: true, Phase: "Running", Ready: true, Runs: true},
		{Name: "c", UID: "u3", Runs: true}}}
	got := lastPods(record.Cluster{Lines: []record.ClusterLine{round}}, 0, 10)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}
