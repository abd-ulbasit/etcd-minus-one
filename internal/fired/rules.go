package fired

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// flagRules is what one flag may do, and what its break and its twin must show.
type flagRules struct {
	mark   string // what its break writes in did, besides "held"
	passes bool   // a message with the mark may leave before the change
	breaks func(index, sightings) error
	// waits says that this message, which came in behind the held change, is what the break
	// needs to happen later. It is nil where the held change alone is the situation.
	waits    func(s sightings, held, later record.Message) bool
	waitsFor string // the same in words
}

func rulesOf(flag string) (flagRules, bool) {
	rules, known := map[string]flagRules{
		record.FlagSkipChange: {mark: record.DidHid, breaks: checkBreak,
			waits: newerOrProgress, waitsFor: "a newer change, or progress at or above its revision"},
		record.FlagSwapChange: {mark: record.DidSwapped, passes: true, breaks: checkSwap,
			waits: nextChange, waitsFor: "the next change of the key"},
		record.FlagDoubleChange: {mark: record.DidDoubled, breaks: checkDouble},
		record.FlagEarlyProgress: {mark: record.DidOvertook, passes: true, breaks: checkEarly,
			waits: progressPast, waitsFor: "progress at or above its revision"},
	}[flag]
	return rules, known
}

// checkWaited wants a twin to have met the situation of its break: on some stream the
// later message came in while the change was held, and left after it.
func checkWaited(x index, seen sightings, rules flagRules) error {
	if rules.waits == nil {
		return nil
	}
	for _, f := range x.order {
		messages := x.flows[f]
		for i, held := range messages {
			if held.Did != record.DidHeld || !seen.carriedBy(held) {
				continue
			}
			// The order of a stream is checked, so a message that was sent left after the held one.
			for _, later := range messages[i+1:] {
				if later.TIn < held.TOut && later.TOut != 0 && rules.waits(seen, held, later) {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("rule: in a twin a later message waited behind the held one: %s", rules.waitsFor)
}

// progressPast is a message without events that tells the watch it has all up to the change.
// Progress for all watches of a stream has watch -1.
func progressPast(s sightings, held, later record.Message) bool {
	return len(later.EventsIn) == 0 && later.Revision >= s.revision &&
		(later.Watch == held.Watch || later.Watch == -1)
}

func newerOrProgress(s sightings, held, later record.Message) bool {
	newer := func(e record.Event) bool { return e.Revision > s.revision }
	return progressPast(s, held, later) ||
		(later.Watch == held.Watch && slices.ContainsFunc(later.EventsIn, newer))
}

func nextChange(s sightings, held, later record.Message) bool {
	return later.Watch == held.Watch && slices.ContainsFunc(later.EventsIn, s.isNext)
}

// checkHeldFromChange is for the breaks that hold the change: "held" marks only its message
// and what is behind it on the same stream.
func checkHeldFromChange(x index, seen sightings) error {
	for _, f := range x.order {
		behind := false
		for _, m := range x.flows[f] {
			behind = behind || seen.carriedBy(m)
			if m.Did == record.DidHeld && !behind {
				return fmt.Errorf("rule: only the change and what is behind it are held: stream %d, pos %d",
					m.Stream, m.Pos)
			}
		}
	}
	return nil
}

// checkNothingOfItsOwn refuses what only the flags for single calls may do: a call that
// minus makes itself, and an answer of etcd that it holds or replaces.
func checkNothingOfItsOwn(log record.Log) error {
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Open:
			if l.For != 0 {
				return fmt.Errorf("rule: minus makes no call of its own for this flag: stream %d", l.Stream)
			}
		case record.Close:
			if l.Ending != nil && l.Ending.Did != record.DidNothing {
				return fmt.Errorf("rule: minus ends no call of its own accord for this flag: stream %d has %q",
					l.Stream, l.Ending.Did)
			}
		}
	}
	return nil
}
