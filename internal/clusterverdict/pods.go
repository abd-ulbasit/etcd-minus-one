package clusterverdict

// The Pods of default at the end of a step: what the last round listed, and what the node ran. A
// table shows them. Nothing here decides.

import (
	"cmp"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Pods is what one round saw of the Pods. A failed list or reading of the node is named, and then
// Listed or Runs being false says nothing.
type Pods struct {
	Round      int64      `json:"round"` // when it began
	ListUnread string     `json:"list_unread"`
	NodeUnread string     `json:"node_unread"`
	Items      []PodAtEnd `json:"items"`
}

// PodAtEnd is one Pod that the list had or the node held.
type PodAtEnd struct {
	Name   string `json:"name"`
	UID    string `json:"uid"`
	Listed bool   `json:"listed"`
	Phase  string `json:"phase"`
	Ready  bool   `json:"ready"`
	Runs   bool   `json:"node_runs"` // a container of it ran
}

// lastPods are the Pods of the last round that began from from on and before to. Without a round
// there, there are none.
func lastPods(c record.Cluster, from, to int64) Pods {
	var last *record.Round
	for _, line := range c.Lines {
		if round, ok := line.(record.Round); ok && round.Start >= from && round.Start < to {
			last = &round
		}
	}
	if last == nil {
		return Pods{}
	}
	return podsOf(*last)
}

// podsOf joins the list of a round with its reading of the node, by the UID. A list or a reading
// that failed is said, so that its absence is not read as "no such Pod".
func podsOf(round record.Round) Pods {
	pods := Pods{Round: round.Start, ListUnread: round.After.Pods.Error, NodeUnread: round.Node.Error}
	byUID := map[string]*PodAtEnd{}
	for _, p := range round.After.Pods.Items {
		byUID[p.UID] = &PodAtEnd{Name: p.Name, UID: p.UID, Listed: true, Phase: p.Phase, Ready: p.Ready}
	}
	for _, sandbox := range round.Node.Items {
		if byUID[sandbox.UID] == nil {
			byUID[sandbox.UID] = &PodAtEnd{Name: sandbox.Name, UID: sandbox.UID}
		}
		running := func(c record.Container) bool { return c.State == record.StateRunning }
		byUID[sandbox.UID].Runs = byUID[sandbox.UID].Runs || slices.ContainsFunc(sandbox.Containers, running)
	}
	for _, p := range byUID {
		pods.Items = append(pods.Items, *p)
	}
	slices.SortFunc(pods.Items, func(a, b PodAtEnd) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.UID, b.UID))
	})
	return pods
}
