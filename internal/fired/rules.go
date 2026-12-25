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
	// holds says that the break keeps the change, for every watch, as long as the twin does.
	holds bool
	// waits says that the message later, which came in behind the held change, is what the
	// break needs to happen later. after is what etcd sent on the stream behind it. waits is
	// nil where the held change alone is the situation.
	waits    func(s sightings, held, later record.Message, after []record.Message) bool
	waitsFor string // the same in words

	// calls judges a row about single calls, in all three variants. It is nil for a row about
	// watches, and all above but mark is then unused.
	calls func(x index, variant Variant, key string, late int64) (Report, error)
	marks map[Variant]callMark // what a variant may mark on a message of a call
	own   bool                 // the break may make a call of its own
	ends  map[Variant]string   // what a variant may do to the end of a call
}

func rulesOf(flag string) (flagRules, bool) {
	rules, known := map[string]flagRules{
		"": {calls: checkRestore}, // row 7 has no flag
		record.FlagAnswerCompacted: {calls: checkRefused, own: true, ends: map[Variant]string{
			Break: record.DidAnswered, Twin: record.DidHeld}},
		record.FlagSkipChange: {mark: record.DidHid, breaks: checkBreak,
			waits: newerOrProgress, waitsFor: "a newer change, or progress at or above its revision"},
		record.FlagSwapChange: {mark: record.DidSwapped, passes: true, breaks: checkSwap,
			waits: nextChange, waitsFor: "the next change of the key"},
		record.FlagDoubleChange: {mark: record.DidDoubled, breaks: checkDouble},
		record.FlagEarlyProgress: {mark: record.DidOvertook, passes: true, breaks: checkEarly, holds: true,
			waits: progressBehind, waitsFor: "progress at or above its revision"},
		record.FlagDropCondition: {calls: checkConditional, marks: map[Variant]callMark{
			Break: {record.DirRequest, record.DidAltered}, Twin: {record.DirRequest, record.DidHeld}}},
		record.FlagLoseWrite: {mark: record.DidHid, calls: checkLost, own: true, marks: map[Variant]callMark{
			Twin: {record.DirResponse, record.DidHeld}}},
		record.FlagStaleRead: {calls: checkStale, marks: map[Variant]callMark{
			Break: {record.DirRequest, record.DidAltered}, Twin: {record.DirResponse, record.DidHeld}}},
	}[flag]
	return rules, known
}

// checkWaited wants a twin to have met the situation of its break: on some stream the
// later message came in while the change was held, and left after it.
//
// A later change that etcd put into the held message itself does not count: it left with the
// change, not after it, so it did not wait behind it. The break accepts both in one message,
// so a good twin can be refused. It is then run again.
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
			for j := i + 1; j < len(messages); j++ {
				later := messages[j]
				if later.TIn < held.TOut && later.TOut != 0 && rules.waits(seen, held, later, messages[j+1:]) {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("rule: in a twin a later message waited behind the held one: %s", rules.waitsFor)
}

func progressBehind(s sightings, held, later record.Message, after []record.Message) bool {
	return progressPast(later, after, held.Watch, s.revision)
}

func newerOrProgress(s sightings, held, later record.Message, after []record.Message) bool {
	newer := func(e record.Event) bool { return e.Revision > s.revision }
	return progressBehind(s, held, later, after) ||
		(later.Watch == held.Watch && slices.ContainsFunc(later.EventsIn, newer))
}

func nextChange(s sightings, held, later record.Message, _ []record.Message) bool {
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

// checkNothingOfItsOwn refuses what only some flags for single calls may do: a call that minus
// makes itself, unless own says the run may have one, and an answer of etcd that it holds or
// replaces on the close line, unless that is what ends names.
func checkNothingOfItsOwn(log record.Log, own bool, ends string) error {
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Open:
			if l.For != 0 && !own {
				return fmt.Errorf("rule: minus makes no call of its own for this flag: stream %d", l.Stream)
			}
		case record.Close:
			if l.Ending != nil && l.Ending.Did != record.DidNothing && l.Ending.Did != ends {
				return fmt.Errorf("rule: minus ends no call of its own accord for this flag: stream %d has %q",
					l.Stream, l.Ending.Did)
			}
		}
	}
	return nil
}
