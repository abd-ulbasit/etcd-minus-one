package cluster

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The holes of what was read on the node: crictl and systemd.

// unread finds a reading of the node that failed where it counts, or one of the programs that
// failed at all: nothing says from when on their restarts would not matter.
func (r *run) unread(step int) string {
	for _, rd := range r.rounds {
		node, programs := rd.Node.Asked, rd.Programs.Asked
		if !node.OK && r.stepOf(node.Start) == step && r.nodeCounts(node.Start) {
			return fmt.Sprintf("the reading of the node failed at %d: %s", node.Start, node.Error)
		}
		if !programs.OK && r.stepOf(programs.Start) == step {
			return fmt.Sprintf("the reading of the programs failed at %d: %s", programs.Start, programs.Error)
		}
	}
	return ""
}

// notBetween finds a round whose node was not read after both lists before and ahead of both
// lists after. Only then may a Pod about which the lists differ run or not.
func (r *run) notBetween(step int) string {
	for _, rd := range r.rounds {
		listed := max(rd.Before.Pods.End, rd.Before.Objects.End)
		listing := min(rd.After.Pods.Start, rd.After.Objects.Start)
		if r.stepOf(rd.Start) == step && (rd.Node.Start < listed || rd.Node.End > listing) {
			return fmt.Sprintf("the node was not read between the two lists of the round at %d", rd.Start)
		}
	}
	return ""
}

// noCountingRound finds a step in which the node was never read late enough to count. It is then
// not known what the node runs.
func (r *run) noCountingRound(step int) string {
	for _, rd := range r.rounds {
		if r.counts(rd, step) {
			return ""
		}
	}
	return "the step has no round that counts: the node was never read 3 minutes after the last request or restart"
}

// counts says whether what the node was read to run in a round is judged in a step. A reading that
// failed where it counts is a hole, which goes before every answer.
func (r *run) counts(rd record.Round, step int) bool {
	return r.stepOf(rd.Node.Start) == step && r.nodeCounts(rd.Node.Start)
}
