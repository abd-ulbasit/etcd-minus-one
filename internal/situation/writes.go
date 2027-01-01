package situation

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// writes is the list, in the order of the calls. Of several requests that name one write, the
// earliest start and the earliest answer count: somebody was told then.
func (s *story) writes() []cluster.Write {
	var list []cluster.Write
	for _, c := range s.calls {
		if !c.write() {
			continue
		}
		w := cluster.Write{Resource: c.object.resource, Name: c.object.name, Version: c.revision(),
			Asked: c.namers[0].start, Confirmed: c.namers[0].end, Gone: c.op == record.CallDelete}
		for _, r := range c.namers {
			w.Asked, w.Confirmed = min(w.Asked, r.start), min(w.Confirmed, r.end)
		}
		list = append(list, w)
	}
	return list
}

// outages are the stops of etcd that cluster.jsonl has, in the order of their times.
func (s *story) outages() []record.Outage {
	var stops []record.Outage
	for _, line := range s.files.Cluster.Lines {
		if o, ok := line.(record.Outage); ok {
			stops = append(stops, o)
		}
	}
	slices.SortFunc(stops, func(a, b record.Outage) int { return cmp.Compare(a.Start, b.Start) })
	return stops
}

// checkRevisions wants what etcd does: each revision goes to one write, and a write that was asked
// after another of its key was answered gets a higher one. Putting an older copy back starts the
// numbers again from there.
func (s *story) checkRevisions() error {
	var putBack []int64
	for _, o := range s.outages() {
		if o.What == record.WhatPutBackOld {
			putBack = append(putBack, o.Start)
		}
	}
	// life is how often an older copy was put back before the call was asked. The start and not the
	// end: the old etcd's answer can arrive just after the written start of the stop. A call asked in
	// that very microsecond counts as before. A mistake here refuses and does not accept.
	life := func(c *call) int {
		n, _ := slices.BinarySearch(putBack, c.start)
		return n
	}
	var before []*call // in the order of their starts
	for _, c := range s.calls {
		if !c.write() {
			continue
		}
		for _, d := range before {
			switch {
			case life(c) != life(d):
			case c.told.Revision == d.told.Revision:
				return fmt.Errorf("rule: etcd gives each revision once: %s, revision %s, at %d has that of %s at %d",
					c.object, c.revision(), c.start, d.object, d.start)
			case c.object == d.object && d.end < c.start && c.told.Revision < d.told.Revision:
				return fmt.Errorf("rule: the writes of a key grow: %s, revision %s, at %d was asked after revision "+
					"%s was answered at %d", c.object, c.revision(), c.start, d.revision(), d.end)
			}
		}
		before = append(before, c)
	}
	return nil
}

// checkWatches wants every change that etcd sent a watch to have been made by a call, a put by a put
// and a delete by a delete. A watch also shows writes that went around minus.
func (s *story) checkWatches() error {
	type change struct {
		object   object
		typ      string
		revision int64
	}
	made := map[change]bool{}
	for _, c := range s.calls {
		if c.write() {
			typ := record.EventPut
			if c.op == record.CallDelete {
				typ = record.EventDelete
			}
			made[change{c.object, typ, c.told.Revision}] = true
		}
	}
	var lost []record.Event
	for _, m := range s.files.Log.Messages() {
		if m.WatchResponse == nil {
			continue
		}
		for _, e := range m.EventsIn {
			if o, ours := objectOf(e.Key); ours && !made[change{o, e.Type, e.Revision}] {
				lost = append(lost, e)
			}
		}
	}
	if len(lost) == 0 {
		return nil
	}
	first := slices.MinFunc(lost, func(a, b record.Event) int { return int(a.Revision - b.Revision) })
	o, _ := objectOf(first.Key)
	return fmt.Errorf("rule: every change that a watch brought was made by a call through minus: no call made "+
		"the %s of %s, revision %d", first.Type, o, first.Revision)
}

// checkOurs wants every accepted write of our client in both logs, with its version, and its request
// inside the time from when we sent it to when we had the answer. "A list asked after the write was
// confirmed" rests on both ends. The end holds for an honest clock because our client reads an answer
// to its end before it takes the time, and the API server takes the time of the audit line before the
// last byte of an accepted answer can go out.
func (s *story) checkOurs() error {
	for _, line := range s.files.Cluster.Lines {
		q, isRequest := line.(record.Request)
		if !isRequest || !q.OK {
			continue
		}
		ours := func(r *request) bool { return r.start >= q.Start && r.end <= q.End }
		if !slices.ContainsFunc(s.calls, func(c *call) bool {
			return c.object == (object{q.Resource, q.Name}) &&
				(q.Version == "" || c.revision() == q.Version) && slices.ContainsFunc(c.namers, ours)
		}) {
			return fmt.Errorf("rule: every accepted write of ours is in both logs, its request inside our time "+
				"from sending to answer: our %s of %s %s, revision %q, sent at %d and answered at %d, is not",
				q.Op, q.Resource, q.Name, q.Version, q.Start, q.End)
		}
	}
	return nil
}

// checkLast wants the last write of our client to be the one create of the ConfigMap end, made
// after its last round.
// checkOurs wants it in both logs, so neither of them was cut off before it.
func (s *story) checkLast() error {
	var end record.Request
	var others []record.Request
	roundsEnded, ends := int64(0), 0
	for _, line := range s.files.Cluster.Lines {
		switch l := line.(type) {
		case record.Request:
			if l.OK && l.Op == record.OpCreate && l.Resource == record.ResourceConfigMaps && l.Name == cluster.EndName {
				end, ends = l, ends+1
			} else if l.OK {
				others = append(others, l)
			}
		case record.Round:
			roundsEnded = max(roundsEnded, l.End)
		}
	}
	const rule = "rule: the logs cover the run to its end: our last write is the create of the ConfigMap end"
	// With two of them, which is the last would hang on the order of the lines.
	if ends != 1 {
		return fmt.Errorf("%s, once: cluster.jsonl has %d accepted creates of it", rule, ends)
	}
	// One write of ours after the other, so also one at the very time of end is not before it.
	for _, q := range others {
		if q.Start >= end.Start {
			return fmt.Errorf("%s: the %s of %s %s was sent at %d, end at %d", rule, q.Op, q.Resource, q.Name,
				q.Start, end.Start)
		}
	}
	// Which create of end is after the last round is said by package cluster, which leaves it out of
	// the requests of the row. One rule, so that the two cannot differ.
	i := cluster.EndWrite(s.files.Cluster.Lines)
	if i < 0 {
		return fmt.Errorf("rule: the logs cover the run to its end: configmaps end is made after the last round: "+
			"it was sent at %d, the round ended at %d", end.Start, roundsEnded)
	}
	if first := s.files.Cluster.Lines[i].(record.Request); first != end {
		return fmt.Errorf("%s, once: the one sent at %d failed", rule, first.Start)
	}
	return nil
}

// checkCovers wants the audit log to have begun before keep was created, and the log of minus to
// go on to the end of the run. From there on, a line that the audit log lacks leaves a write alone.
func (s *story) checkCovers() error {
	keep := object{record.ResourcePods, "keep"}
	i := slices.IndexFunc(s.requests, func(r *request) bool {
		return r.object == keep && r.verb == verbCreate && r.sub == "" && r.confirmed
	})
	if i < 0 {
		return fmt.Errorf("rule: the logs cover the run from before the create of keep: the audit log has no " +
			"confirmed create of pods keep")
	}
	created := s.requests[i].start
	if !slices.ContainsFunc(s.files.Audit, func(e record.AuditEvent) bool { return e.End < created }) {
		return fmt.Errorf("rule: the logs cover the run from before the create of keep: the audit log has no "+
			"line from before the create of pods keep at %d", created)
	}
	if end, last := endOfRun(s.files.Cluster), lastTime(s.files.Log); last < end {
		return fmt.Errorf("rule: the logs cover the run to its end: the log of minus stops at %d, "+
			"cluster.jsonl goes on to %d", last, end)
	}
	return nil
}

func endOfRun(c record.Cluster) int64 {
	var end int64
	for _, line := range c.Lines {
		switch l := line.(type) {
		case record.Request:
			end = max(end, l.End)
		case record.Round:
			end = max(end, l.End)
		case record.Step:
			end = max(end, l.Ready)
		case record.Outage:
			end = max(end, l.Ready)
		}
	}
	return end
}

func lastTime(log record.Log) int64 {
	var last int64
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Open:
			last = max(last, l.T)
		case record.Message:
			last = max(last, l.TIn, l.TOut)
		case record.Close:
			last = max(last, l.T)
		}
	}
	return last
}
