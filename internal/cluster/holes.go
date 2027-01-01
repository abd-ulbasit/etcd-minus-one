package cluster

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// hole says why a step cannot be judged, or "".
func (r *run) hole(step int) string {
	for _, find := range []func(int) string{r.longRestart, r.gap, r.failed, r.unread, r.notBetween, r.notGot,
		r.notAnswered, r.noCountingRound, r.troubled} {
		if reason := find(step); reason != "" {
			return reason
		}
	}
	return ""
}

func (r *run) longRestart(step int) string {
	for _, s := range r.stops() {
		if r.stepOf(s.start) == step && s.ready-s.start > longestRestart {
			return fmt.Sprintf("the restart or outage of ours at %d took more than 3 minutes", s.start)
		}
	}
	return ""
}

// gap looks for a time without a round, not counting our stops. It counts against the step in
// which it began and the one in which it ended. A round that takes as long is such a time too: it
// looked at the cluster at its two ends only.
func (r *run) gap(step int) string {
	last := r.firstRequest
	for _, rd := range r.rounds {
		if rd.Start < r.firstRequest {
			continue
		}
		if r.outside(last, rd.Start) > longestGap && (r.stepOf(last) == step || r.stepOf(rd.Start) == step) {
			return fmt.Sprintf("more than 30 seconds without a round before %d", rd.Start)
		}
		if r.stepOf(rd.Start) == step && r.outside(rd.Start, rd.End) > longestGap {
			return fmt.Sprintf("the round at %d took more than 30 seconds", rd.Start)
		}
		last = rd.End
	}
	return ""
}

// outside is how much of the time from one moment to a later one we had nothing stopped.
func (r *run) outside(from, to int64) int64 {
	rest := to - from
	for _, s := range r.stops() {
		rest -= max(0, min(to, s.ready)-max(from, s.start))
	}
	return rest
}

// askedIn is when each get and list of a round was asked and answered.
func askedIn(rd record.Round) []record.Asked {
	all := []record.Asked{rd.Before.Pods.Asked, rd.Before.Objects.Asked, rd.After.Pods.Asked, rd.After.Objects.Asked}
	for _, get := range rd.Gets {
		all = append(all, get.Asked)
	}
	return all
}

// failed finds a get or list that failed where it counts.
func (r *run) failed(step int) string {
	for _, rd := range r.rounds {
		for _, a := range askedIn(rd) {
			if !a.OK && r.stepOf(a.Start) == step && r.listsCount(a.Start) && !r.excused(a.End) {
				return fmt.Sprintf("a get or list failed at %d: %s", a.Start, a.Error)
			}
		}
	}
	return ""
}

// notGot finds a round without a get of a Pod that the node in the round before or an earlier
// request of ours named. Those that its first list names are there: the reader sees to that.
func (r *run) notGot(step int) string {
	var onNode record.NodePods // in the round before: none when its reading failed
	for _, rd := range r.rounds {
		if r.stepOf(rd.Start) == step {
			for _, p := range onNode {
				if !getsPod(rd, p.Name) {
					return fmt.Sprintf("the round at %d has no get of the Pod %s, which the node named in the round before",
						rd.Start, p.Name)
				}
			}
			for _, q := range r.requests {
				if q.Resource == record.ResourcePods && q.Start < rd.Start && !getsPod(rd, q.Name) {
					return fmt.Sprintf("the round at %d has no get of the Pod %s, which we asked for", rd.Start, q.Name)
				}
			}
		}
		onNode = rd.Node.Items
	}
	return ""
}

func getsPod(rd record.Round, name string) bool {
	return slices.ContainsFunc(rd.Gets, func(g record.Get) bool {
		return g.Resource == record.ResourcePods && g.Name == name
	})
}

// notAnswered finds an object of ours about which the step has no answer. It wants both lists,
// which say what is not there, and a get of the object of the row and of each Pod we asked for.
func (r *run) notAnswered(step int) string {
	object := r.row.Object
	wanted := []answer{
		{how: record.HowList, resource: record.ResourcePods},
		{how: record.HowList, resource: object.Resource},
		{how: record.HowGet, resource: object.Resource, name: object.Name},
	}
	for _, q := range r.requests {
		if q.Resource == record.ResourcePods {
			wanted = append(wanted, answer{how: record.HowGet, resource: q.Resource, name: q.Name})
		}
	}
	answers := slices.Concat(r.answers()...)
	for _, w := range wanted {
		about := func(a answer) bool {
			return r.stepOf(a.start) == step && a.how == w.how && a.resource == w.resource && a.name == w.name
		}
		if !slices.ContainsFunc(answers, about) {
			return fmt.Sprintf("the step has no answer to a %s of %s %s", w.how, w.resource, w.name)
		}
	}
	return ""
}
