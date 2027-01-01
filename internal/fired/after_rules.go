package fired

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkActedOn wants the flag on the target and on no other change of its key: none from before
// the key of -after, not a later one instead, not a later one as well.
func (x index) checkActedOn(seen sightings, born int64) error {
	var acted []int64
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			for _, e := range actedEvents(seen, m) {
				if e.Key == seen.key {
					acted = append(acted, e.Revision)
				}
			}
		}
	}
	slices.Sort(acted)
	acted = slices.Compact(acted)
	// That it acted on nothing at all is for the rules of the variant.
	switch {
	case len(acted) == 0:
		return nil
	case acted[0] <= born:
		return fmt.Errorf("rule: the flag acted on no change from before the key of -after was created "+
			"at revision %d: it acted on revision %d", born, acted[0])
	case len(acted) > 1:
		return fmt.Errorf("rule: the flag acts on one change alone, revision %d: it acted on %v",
			seen.revision, acted)
	case acted[0] != seen.revision:
		return fmt.Errorf("rule: the flag takes the first change after the key of -after, revision %d: "+
			"it took the later one at %d", seen.revision, acted[0])
	}
	return nil
}

// actedEvents are the events the flag did something to in this message, a watch response: nothing
// else may be marked in a row about watches. A held message with the
// target is held for the target: what etcd put beside it only waits with it.
func actedEvents(seen sightings, m record.Message) []record.Event {
	switch {
	case m.Did == record.DidHid:
		cut, _ := removed(m.EventsIn, m.EventsOut)
		return cut
	case m.Did != record.DidHeld:
		return nil
	case seen.carriedBy(m):
		return []record.Event{{Key: seen.key, Revision: seen.revision}}
	}
	return m.EventsIn
}

// checkWatchedSince wants a watch that was there before the key of -after and was sent the target.
// etcd sends a watch every change of its keys in order, so that one would also have been sent any
// change between the two. Without it the target may not be the first. A header below the revision
// of the create says that etcd sent that message before the create.
func (x index) checkWatchedSince(seen sightings, born int64) error {
	began := map[watch]int64{} // the header revision of the first response of each watch
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse == nil {
				continue
			}
			w := watch{m.Stream, m.Watch}
			if _, known := began[w]; !known {
				began[w] = m.Revision
			}
			// A revision of 0 says nothing.
			if seen.carriedBy(m) && began[w] > 0 && began[w] < born {
				return nil
			}
		}
	}
	return fmt.Errorf("rule: a watch that was open before the key of -after was created, at %d, was sent "+
		"the target, revision %d: otherwise it may not be the first", born, seen.revision)
}

// checkOthersPassed wants every change of the key that the flag did not hold to have left at once,
// or right behind the held one, and every change that etcd sent to have been sent on to some watch.
// late is the delay of the row: a message that waited less was not held by the flag. target is the
// revision of the target, 0 if the target is a call.
func (x index) checkOthersPassed(key string, target, late int64) error {
	ofKey := func(e record.Event) bool { return e.Key == key }
	sent := map[int64]bool{}
	var changes []int64
	for _, f := range x.order {
		var held []record.Message // those ahead of m, which are few
		for _, m := range x.flows[f] {
			if m.WatchResponse == nil || !slices.ContainsFunc(m.EventsIn, ofKey) {
				continue
			}
			for _, e := range m.EventsIn {
				if ofKey(e) {
					changes = append(changes, e.Revision)
				}
			}
			for _, e := range m.EventsOut {
				// A message that was not sent may still name its events.
				sent[e.Revision] = sent[e.Revision] || m.TOut != 0
			}
			if m.Did == record.DidHeld {
				held = append(held, m)
			} else if m.TOut-m.TIn >= late && !waitedBehind(held, m, late) {
				return fmt.Errorf("rule: every other change of the key passed at once, or waited behind the "+
					"held one and left less than the delay after it: stream %d, pos %d waited %d us", m.Stream, m.Pos, m.TOut-m.TIn)
			}
		}
	}
	// The target may be hidden from every watch, and only it.
	for _, revision := range changes {
		if !sent[revision] && revision != target {
			return fmt.Errorf("rule: every other change of the key was sent on: no watch was sent revision %d",
				revision)
		}
	}
	return nil
}

// waitedBehind says that m, which waited late or more, did so behind a held message of its stream:
// it left less than late after that one. So it came in before that one left. A message that is
// written right behind the held one leaves after it, and may so have waited longer than it did.
// held are the held messages before m on the stream.
func waitedBehind(held []record.Message, m record.Message, late int64) bool {
	return slices.ContainsFunc(held, func(h record.Message) bool { return m.TOut-h.TOut < late })
}

// checkOtherCalls wants every other call that names the key passed on at once.
func (x index) checkOtherCalls(key string, target int, late int64) error {
	for _, c := range x.clientCalls() {
		if c.stream == target || !c.on(key) {
			continue
		}
		for _, m := range append([]record.Message{c.request}, c.answers...) {
			if m.TOut-m.TIn >= late {
				return fmt.Errorf("rule: every other call of the key passed at once: stream %d, %s waited %d us",
					m.Stream, m.Dir, m.TOut-m.TIn)
			}
		}
	}
	return nil
}
