package fired

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// sightings are the watch responses in which etcd sent the change the flag names.
type sightings struct {
	typ, key string // the type is PUT, DELETE, CREATE or UPDATE, as the flag says it
	only     int64  // the one revision that is the target, 0 if any match is: see CheckCluster
	revision int64
	next     int64            // of the first change of the key after the target, 0 if there is none
	messages []record.Message // in the order minus got them
}

func (s sightings) isTarget(e record.Event) bool {
	switch {
	case e.Key != s.key || (s.only != 0 && e.Revision != s.only):
		return false
	case s.typ == "CREATE":
		return e.Type == record.EventPut && e.Created.N == e.Revision
	case s.typ == "UPDATE":
		return e.Type == record.EventPut && e.Created.N != e.Revision
	}
	return e.Type == s.typ
}

func (s sightings) isNext(e record.Event) bool { return e.Key == s.key && e.Revision == s.next }

// carriedBy says that etcd sent the change in this message.
func (s sightings) carriedBy(m record.Message) bool {
	return m.WatchResponse != nil && slices.ContainsFunc(m.EventsIn, s.isTarget)
}

// nextAfter is the revision of the first change of the key after the given one, 0 if there is none.
func (x index) nextAfter(key string, revision int64) int64 {
	var later []int64
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse != nil {
				for _, e := range m.EventsIn {
					if e.Key == key && e.Revision > revision {
						later = append(later, e.Revision)
					}
				}
			}
		}
	}
	if len(later) == 0 {
		return 0
	}
	return slices.Min(later)
}

// find looks for the target. It must be there, and only once: with two changes to choose
// from we could not say which one the run was about.
func (x index) find(s sightings) (sightings, error) {
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse == nil {
				continue
			}
			found := false
			for _, e := range m.EventsIn {
				if !s.isTarget(e) {
					continue
				}
				if s.revision != 0 && s.revision != e.Revision {
					return s, fmt.Errorf("rule: the target has one revision: %s %s has %d and %d",
						s.typ, s.key, s.revision, e.Revision)
				}
				s.revision, found = e.Revision, true
			}
			if found {
				s.messages = append(s.messages, m)
			}
		}
	}
	if len(s.messages) == 0 {
		return s, fmt.Errorf("rule: the target was seen: no watch response from etcd has %s %s", s.typ, s.key)
	}
	slices.SortStableFunc(s.messages, func(a, b record.Message) int { return cmp.Compare(a.TIn, b.TIn) })
	s.next = x.nextAfter(s.key, s.revision)
	return s, nil
}

// delivered says that this message took the change to its watch.
func (s sightings) delivered(m record.Message) bool {
	return m.TOut != 0 && slices.ContainsFunc(m.EventsOut, s.isTarget)
}

func (s sightings) got() []Got {
	var got []Got
	for _, m := range s.messages {
		if s.delivered(m) {
			got = append(got, Got{Stream: m.Stream, Watch: m.Watch, T: m.TOut})
		}
	}
	return got
}

func checkVariant(x index, seen sightings, rules flagRules, want Want) error {
	switch want.Variant {
	case Break:
		if err := rules.breaks(x, seen); err != nil || !rules.holds {
			return err
		}
		return checkDelays(x, seen, want.hold.Microseconds())
	case Twin:
		return checkTwin(x, seen, rules, want.Late.Microseconds())
	}
	return checkClean(x, seen)
}

func checkClean(x index, seen sightings) error {
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.Did != record.DidNothing {
				return fmt.Errorf("rule: in a clean run did is empty: stream %d, pos %d has %q",
					m.Stream, m.Pos, m.Did)
			}
		}
	}
	if len(seen.got()) == 0 {
		return fmt.Errorf("rule: in a clean run a watch got the change: minus never sent it on")
	}
	return nil
}

// checkTwin wants a change that was late and nothing worse, in the situation of its break.
// It is one rule for every row: only the situation differs.
func checkTwin(x index, seen sightings, rules flagRules, late int64) error {
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			switch {
			case m.Did != record.DidNothing && m.Did != record.DidHeld:
				return fmt.Errorf("rule: in a twin nothing is hidden, altered or moved: stream %d, pos %d has %q",
					m.Stream, m.Pos, m.Did)
			case m.Did == record.DidHeld && !slices.ContainsFunc(m.EventsIn, seen.isTarget):
				return fmt.Errorf("rule: only the change is held: stream %d, pos %d", m.Stream, m.Pos)
			}
		}
	}
	if err := checkDelays(x, seen, late); err != nil {
		return err
	}
	return checkWaited(x, seen, rules)
}

func checkDelays(x index, seen sightings, late int64) error {
	first, limit := seen.messages[0], blockTimeout.Microseconds()
	// A message that was never sent has t_out 0, so its wait is below 0. checkTimes has
	// refused one that was sent too late.
	if first.Did != record.DidHeld || first.TOut-first.TIn < late {
		return fmt.Errorf("rule: the first watch that saw the target got it, held, %d us or more "+
			"after first sight: stream %d has did %q and t_out %d, first seen %d",
			late, first.Stream, first.Did, first.TOut, first.TIn)
	}
	for _, m := range seen.messages {
		if !seen.delivered(m) {
			// Only a stream that closed before the change was due excuses a watch that was
			// waiting for it. checkTimes has seen to it that an unsent message has a close.
			due := first.TIn + late
			if end := x.closes[m.Stream].T; (m.TIn < due || m.Did == record.DidHeld) && end >= due {
				return fmt.Errorf("rule: every watch that saw it during the delay got it on time: "+
					"stream %d was not sent it, closed at %d, due at %d", m.Stream, end, due)
			}
			continue
		}
		wait := m.TOut - first.TIn
		if wait < late {
			return fmt.Errorf("rule: no watch got it earlier than the delay: stream %d after %d us", m.Stream, wait)
		}
		// A watch that comes back later gets it then. One that saw it during the delay is on time.
		if m.TIn-first.TIn < late && wait >= limit {
			return fmt.Errorf("rule: every watch that saw it during the delay got it on time: "+
				"stream %d after %d us", m.Stream, wait)
		}
	}
	return nil
}

// checkBreak wants one change that no watch ever got, on a watch that went on after losing it.
func checkBreak(x index, seen sightings) error {
	var lost []record.Message
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			switch m.Did {
			case record.DidHeld:
				return fmt.Errorf("rule: in a break nothing is held: stream %d, pos %d", m.Stream, m.Pos)
			case record.DidHid:
				cut, _ := removed(m.EventsIn, m.EventsOut)
				for _, e := range cut {
					if !seen.isTarget(e) {
						return fmt.Errorf("rule: the flag hides only the change: stream %d, pos %d hid %+v",
							m.Stream, m.Pos, e)
					}
				}
				lost = append(lost, m)
			}
		}
	}
	if len(lost) == 0 {
		return fmt.Errorf("rule: the change was hidden: no message has did %q", record.DidHid)
	}
	if err := checkNobodyGotIt(x, seen.revision); err != nil {
		return err
	}
	return checkSomethingLater(x, lost, seen.revision)
}

// checkNobodyGotIt looks at the revision, not the key: nothing of that revision may arrive.
func checkNobodyGotIt(x index, revision int64) error {
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse == nil || m.TOut == 0 {
				continue
			}
			for _, e := range m.EventsOut {
				if e.Revision == revision {
					return fmt.Errorf("rule: the hidden revision is in nobody's events_out: "+
						"stream %d, pos %d sent %d", m.Stream, m.Pos, revision)
				}
			}
		}
	}
	return nil
}

// checkSomethingLater wants proof that a watch moved past the change. Until then it is only late.
//
// A message with a t_out may still not have arrived: gRPC only took it, and the stream may have
// been cut right after. This rule is not made stricter for that, because in run A the later
// message is normally the last one on its stream (issue 48). Instead the verdict of package agree
// refuses a break unless the client itself shows the later message: etcd's checker must say
// Reliable, and none of the three questions may be "cannot judge".
func checkSomethingLater(x index, lost []record.Message, revision int64) error {
	for _, l := range lost {
		responses := x.flows[flow{l.Stream, record.DirResponse}]
		for i, m := range responses {
			if m.Pos >= l.Pos && m.TOut != 0 && movedPast(m, responses[i+1:], l.Watch, revision) {
				return nil
			}
		}
	}
	return fmt.Errorf("rule: a later message, a newer event or progress at or above revision %d, "+
		"is sent on a watch that lost the change", revision)
}

// movedPast says whether m told the watch of something at or after the hidden revision.
// after is what etcd sent on the same stream behind m.
func movedPast(m record.Message, after []record.Message, watch, revision int64) bool {
	if len(m.EventsIn) > 0 {
		newer := func(e record.Event) bool { return e.Revision > revision }
		return m.Watch == watch && slices.ContainsFunc(m.EventsOut, newer)
	}
	return progressPast(m, after, watch, revision)
}

// progressPast says whether m, a message without events, told the watch that it has all up to
// the revision. after is what etcd sent on the same stream behind m.
func progressPast(m record.Message, after []record.Message, watch, revision int64) bool {
	if len(m.EventsIn) > 0 || m.Revision < revision {
		return false
	}
	// Progress for all watches of a stream has watch -1. etcd also answers a refused create
	// with watch -1, and the log has no field that tells the two apart. So this can take a
	// refused create for progress.
	if m.Watch == -1 {
		return true
	}
	// The log cannot tell progress of one watch from the answer to a cancel, which is also
	// empty. Nothing follows a cancel, so it only counts if the watch is answered again.
	return m.Watch == watch &&
		slices.ContainsFunc(after, func(next record.Message) bool { return next.Watch == watch })
}
