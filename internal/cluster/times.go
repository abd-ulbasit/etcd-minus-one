package cluster

import (
	"slices"
	"time"
)

// When something counts. From the PRD and docs/milestones/3.md.
const (
	second = int64(time.Second / time.Microsecond)
	// quietTime is how long after our last request get and list are compared.
	quietTime = 30 * second
	// settleTime is how long after our last request, or after a stopped program is ready again,
	// what the node runs counts. Programs in a cluster retry at growing intervals.
	settleTime = 3 * 60 * second
	// longestRestart is how long a restart of ours may take, by the PRD. The same limit is taken for a
	// stop of etcd.
	longestRestart = 3 * 60 * second
	// longestGap is how long there may be no round outside our restarts and outages.
	longestGap = 30 * second
)

// steps is the number of steps of healing.
const steps = 3

// stop is a time in which we had stopped a program: from the stop until it was ready again.
type stop struct{ start, ready int64 }

// stops are the restarts and the outages.
func (r *run) stops() []stop {
	var all []stop
	for _, o := range r.outages {
		all = append(all, stop{o.Start, o.Ready})
	}
	for _, s := range r.restarts {
		all = append(all, stop{s.Start, s.Ready})
	}
	return all
}

// stepOf is the step in which something asked at t belongs, from 0, or -1 before our first request.
func (r *run) stepOf(t int64) int {
	switch {
	case t < r.firstRequest:
		return -1
	case t < r.restarts[0].Start:
		return 0
	case t < r.restarts[1].Start:
		return 1
	}
	return 2
}

// listsCount says whether a get or list asked at start is late enough to be compared with another,
// and a failed one to be a reason. A restart or a stop starts no new wait.
func (r *run) listsCount(start int64) bool { return start >= r.lastRequest+quietTime }

// nodeCounts says whether what the node was read to run at start counts. While we have a program
// stopped it does not: the time from its being ready is still to come.
func (r *run) nodeCounts(start int64) bool {
	from := r.lastRequest
	for _, s := range r.stops() {
		if s.start <= start {
			from = max(from, s.ready)
		}
	}
	return start >= from+settleTime
}

// excused says whether a request that failed at end is no answer, and no hole either: it failed
// between a stop of ours and the moment the program was ready again.
func (r *run) excused(end int64) bool {
	return slices.ContainsFunc(r.stops(), func(s stop) bool { return end >= s.start && end <= s.ready })
}
