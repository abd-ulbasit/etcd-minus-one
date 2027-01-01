package cluster

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The holes of what was read on the node: crictl and systemd.

// unread finds a reading of the node or of the programs that failed in a round that counts. A
// failed one of the programs before that loses nothing: a later reading shows every restart by its
// attempt and start.
func (r *run) unread(step int) string {
	for _, rd := range r.rounds {
		node, programs := rd.Node.Asked, rd.Programs.Asked
		if !r.counts(rd, step) {
			continue
		}
		if !node.OK {
			return fmt.Sprintf("the reading of the node failed at %d: %s", node.Start, node.Error)
		}
		if !programs.OK {
			return fmt.Sprintf("the reading of the programs failed at %d: %s", programs.Start, programs.Error)
		}
	}
	return ""
}

// readBeforeStops wants the last reading of the programs before each stop of ours. After the stop a
// new start is taken for ours, so a restart that nobody asked for just before it would not be seen.
func (r *run) readBeforeStops() {
	for _, s := range r.stops() {
		var last *record.Asked
		for _, rd := range r.rounds {
			if rd.End <= s.start {
				last = &rd.Programs.Asked
			}
		}
		switch {
		case last == nil:
			r.addTrouble(s.start, "there is no reading of the programs before our stop at %d", s.start)
		case !last.OK:
			r.addTrouble(last.Start, "the last reading of the programs before our stop at %d failed: %s",
				s.start, last.Error)
		}
	}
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
