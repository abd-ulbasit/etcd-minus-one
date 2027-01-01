package cluster

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Question 6, second part: the node runs what the lists show as running.

// podID is one Pod: a later one of the same name has another UID.
type podID struct{ name, uid string }

// differences are the Pods about which the node and both lists of a round disagree, in order. A
// Pod about which the lists differ may run or not. It is nil when one of the three was not read.
func differences(rd record.Round) []podID {
	if !rd.Node.OK || !rd.Before.Pods.OK || !rd.After.Pods.OK {
		return nil
	}
	before, after := shownRunning(rd.Before.Pods.Items), shownRunning(rd.After.Pods.Items)
	onNode := runningOn(rd.Node.Items)
	// A Pod that only the list after shows as running is one about which the lists differ.
	all := maps.Clone(before)
	maps.Copy(all, onNode)
	var differ []podID
	for p := range all {
		if before[p] == after[p] && before[p] != onNode[p] {
			differ = append(differ, p)
		}
	}
	slices.SortFunc(differ, func(a, b podID) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.uid, b.uid)) })
	return differ
}

func shownRunning(items record.Pods) map[podID]bool {
	running := map[podID]bool{}
	for _, p := range items {
		if p.Phase == record.PhaseRunning {
			running[podID{p.Name, p.UID}] = true
		}
	}
	return running
}

// runningOn are the Pods of which the node has a running container.
func runningOn(node record.NodePods) map[podID]bool {
	running := map[podID]bool{}
	for _, p := range node {
		if slices.ContainsFunc(p.Containers, func(c record.Container) bool { return c.State == record.StateRunning }) {
			running[podID{p.Name, p.UID}] = true
		}
	}
	return running
}

// lastOfItsStep says whether the node of the next round, if there is one, was read in a later step.
// The starts of the two rounds would say the same, as a round that a stop begins in is refused: only a
// node read in no time at the very moment a stop begins could tell them apart. So no test does.
func (r *run) lastOfItsStep(i int) bool {
	return i+1 == len(r.rounds) || r.stepOf(r.rounds[i+1].Node.Start) != r.stepOf(r.rounds[i].Node.Start)
}

// nodeAndLists is the second part of question 6 for one step. A difference counts when two rounds
// in a row show it for the same Pod, because the kubelet starts a container before it reports it.
// It marks the later round of such a pair as wrong, also one too early to count: the time from
// which all was right is after it.
func (r *run) nodeAndLists(step int, wrong map[int]bool) questions.Result {
	result := yes()
	for i, rd := range r.rounds {
		if r.stepOf(rd.Node.Start) != step {
			continue
		}
		var previous []podID // those of the round before, if it is of this step
		if i > 0 && r.stepOf(r.rounds[i-1].Node.Start) == step {
			previous = differences(r.rounds[i-1])
		}
		for _, p := range differences(rd) {
			twice := slices.Contains(previous, p)
			if twice {
				wrong[i] = true
			}
			if !r.counts(rd, step) {
				continue
			}
			told := fmt.Sprintf("the node and the lists differ about the Pod %s, UID %s, at %d", p.name, p.uid, rd.Node.Start)
			switch {
			case twice && r.counts(r.rounds[i-1], step):
				result = worse(result, no(told+", and in the round before"))
			case r.lastOfItsStep(i):
				result = worse(result, cannot(told+", in the last round of the step alone"))
			}
		}
	}
	return result
}
