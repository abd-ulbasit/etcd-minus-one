package fired

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func (x index) checkAfter(rules flagRules, want Want, target sightings) (Report, error) {
	born, err := x.bornOnce(want.after)
	if err != nil {
		return Report{}, err
	}
	if rules.calls != nil {
		return x.afterCall(rules, want, target.key, born)
	}
	return x.afterWatch(rules, want, target, born.told().Revision)
}

// bornOnce is the one create of the key. With two we could not say which one minus waited for.
func (x index) bornOnce(key string) (unary, error) {
	var creates []unary
	for _, c := range x.clientCalls() {
		if c.creates(key) && c.told().Accepted {
			creates = append(creates, c)
		}
	}
	if len(creates) != 1 || !creates[0].answered() {
		return unary{}, fmt.Errorf("rule: the key of -after was created exactly once, and that was confirmed: "+
			"etcd accepted %d creates of %s", len(creates), key)
	}
	revision := creates[0].told().Revision
	// A watch also shows a create whose call is not in the log.
	for _, e := range x.changesOf(key) {
		if e.Type == record.EventPut && e.Created.N != revision {
			return unary{}, fmt.Errorf("rule: the key of -after was created exactly once, at revision %d: "+
				"a watch shows %s created at %d", revision, key, e.Created.N)
		}
	}
	return creates[0], nil
}

// changesOf are the events of the key that etcd sent, once for each time it sent one.
func (x index) changesOf(key string) []record.Event {
	var events []record.Event
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.WatchResponse == nil {
				continue
			}
			for _, e := range m.EventsIn {
				if e.Key == key {
					events = append(events, e)
				}
			}
		}
	}
	return events
}

func (x index) afterWatch(rules flagRules, want Want, target sightings, born int64) (Report, error) {
	target.only = x.firstAbove(target, born)
	seen, err := x.find(target)
	if err != nil {
		return Report{}, fmt.Errorf("rule: the target was seen after the key of -after was created "+
			"at revision %d: %w", born, err)
	}
	// Before the rules of the variant, which would name another change less clearly.
	if err := x.checkActedOn(seen, born); err != nil {
		return Report{}, err
	}
	if err := x.checkWatchedSince(seen, born); err != nil {
		return Report{}, err
	}
	if err := checkVariant(x, seen, rules, want); err != nil {
		return Report{}, err
	}
	if err := x.checkOthersPassed(seen.key, seen.revision, want.hold.Microseconds()); err != nil {
		return Report{}, err
	}
	return Report{Revision: seen.revision, FirstSeen: seen.messages[0].TIn,
		Got: seen.got(), Compactions: x.compactions()}, nil
}

// firstAbove is the lowest revision of a matching change above born. Without one it is a revision
// that nothing has, so that no change is found.
func (x index) firstAbove(target sightings, born int64) int64 {
	first := int64(math.MaxInt64)
	for _, e := range x.changesOf(target.key) {
		if target.isTarget(e) && e.Revision > born {
			first = min(first, e.Revision)
		}
	}
	return first
}

// afterCall is for a row about a single call. The target is the first update of the key that
// began after minus could know of the create. minus acts on that one call, or on none in a clean run.
func (x index) afterCall(rules flagRules, want Want, key string, born unary) (Report, error) {
	var later []unary
	for _, c := range x.clientCalls() {
		if !c.updates(key) || c.request.TIn < born.answer.TIn {
			continue
		}
		// minus waits from etcd's answer on. For a call that began while that answer was here, from its
		// first to its last microsecond, we cannot know on which side of that minus saw it.
		if c.request.TIn <= born.answer.TOut {
			return Report{}, fmt.Errorf("rule: no update of the target began while the create of the key of "+
				"-after was being answered: stream %d", c.stream)
		}
		later = append(later, c)
	}
	slices.SortStableFunc(later, func(a, b unary) int { return cmp.Compare(a.request.TIn, b.request.TIn) })
	if len(later) == 0 || (len(later) > 1 && later[0].request.TIn == later[1].request.TIn) {
		return Report{}, fmt.Errorf("rule: one update of the target is the first that began after the key "+
			"of -after was created: %s", key)
	}
	target := later[0]
	if err := x.checkTargetCall(want.Variant, later); err != nil {
		return Report{}, err
	}
	if _, err := rules.calls(x, want.Variant, key, want.hold.Microseconds()); err != nil {
		return Report{}, err
	}
	if err := x.checkOtherCalls(key, target.stream, want.hold.Microseconds()); err != nil {
		return Report{}, err
	}
	if err := x.checkOthersPassed(key, 0, want.hold.Microseconds()); err != nil {
		return Report{}, err
	}
	return reportOf(x, target), nil
}

// checkTargetCall wants the flag on the first of the later updates. A clean run has no flag: there
// the updates of the row must have been confirmed.
func (x index) checkTargetCall(variant Variant, later []unary) error {
	if variant == Clean {
		accepted := slices.DeleteFunc(slices.Clone(later), func(c unary) bool { return !c.accepted() })
		if !later[0].accepted() || len(accepted) < 2 {
			return fmt.Errorf("rule: in a clean run the first update after the key of -after, and another one, "+
				"were confirmed: %d were, the first is stream %d", len(accepted), later[0].stream)
		}
		return nil
	}
	marked, err := x.theMarkedCall()
	if err != nil {
		return err
	}
	if marked.stream != later[0].stream {
		return fmt.Errorf("rule: the flag takes the first update that began after the key of -after was "+
			"created: that is stream %d, it took stream %d", later[0].stream, marked.stream)
	}
	return nil
}
