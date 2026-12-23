package questions

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Times in a file are whole microseconds, so two of them can be equal. These cases hold down what
// each limit does exactly on it, and one microsecond past it.

// endOfRound is when the list of the round that began at this second ended.
func endOfRound(seconds float64) int64 {
	n := roundNumber(seconds)
	for _, a := range good().Answers() {
		if a.Round == n && a.How == record.HowList {
			return a.End
		}
	}
	panic("no list")
}

func edits(all ...edit) edit {
	return func(o *record.Observation) {
		for _, e := range all {
			e(o)
		}
	}
}

func restartStarts(t int64) edit {
	return change(theRestart, func(r *record.Restart) { r.Start = t })
}

// shifted moves the round that began at this second by so many microseconds.
func shifted(seconds float64, by int64) edit {
	n := roundNumber(seconds)
	return change(func(a record.Answer) bool { return a.Round == n },
		func(a *record.Answer) { a.Start, a.End = a.Start+by, a.End+by })
}

// The only round after the restart begins at the very moment the API server is ready and the
// watch opens, more than 30 seconds after the round before.
func readyAsTheRoundBegins() edit {
	return edits(drop(roundsBetween(220, 250)), drop(roundsBetween(251, 999)), drop(lone(221)),
		change(theRestart, func(r *record.Restart) { r.Ready = at(250) }),
		change(eventAt(223), func(w *record.Watch) { w.T = at(250) }))
}

func TestOnTheLimit(t *testing.T) {
	// 30 seconds between round 59 and round 89, to the microsecond.
	gap := edits(drop(roundsBetween(60, 89)), shifted(89, endOfRound(59)+30_000_000-at(89)))
	check(t, []row{
		{"an answer that starts as the write ends may show the state before", change(lone(221), func(a *record.Answer) {
			a.Start, a.End, a.Objects = at(43), at(43.1), gone.list()
		}), allYes},
		{"an answer that ends as the write starts may not show it", change(lone(5), func(a *record.Answer) {
			a.Start, a.End, a.Objects = at(42), at(42.5), after.list()
		}), verdicts{No, Yes, Yes}},
		{"a change seen as its write begins", change(eventAt(41.5), func(w *record.Watch) { w.T = at(41) }), allYes},
		{"the watch closes as the second one opens", change(eventAt(211), func(w *record.Watch) { w.T = at(223) }), allYes},
		{"a write of another object is not ours to order",
			insert(writeAt(1), write(record.OpUpdate, "other", "9", 1.5, 1.8)), allYes},
		{"a write of no length", change(writeAt(1), func(w *record.Write) { w.End = w.Start }), allYes},
		{"a write that starts as the one before ends", change(writeAt(3), func(w *record.Write) { w.Start = at(2) }), allYes},
		{"an answer of no length", change(lone(5), func(a *record.Answer) { a.End = a.Start }), allYes},
		{"a restart of no length", change(theRestart, func(r *record.Restart) { r.Ready = r.Start }), allYes},
		{"the round before the delete ends as it starts", edits(drop(roundsBetween(34, 40)),
			change(writeAt(41), func(w *record.Write) { w.Start = endOfRound(40) })), allYes},
		{"the restart starts as an answer ends", restartStarts(endOfRound(203)), allYes},
		{"ready as the next round begins", readyAsTheRoundBegins(), allYes},
		{"the watch ends as the restart starts", change(eventAt(211), func(w *record.Watch) { w.T = at(210) }), allYes},
		{"the second watch ends after the last round", change(eventAt(285), func(w *record.Watch) {
			w.T = endOfRound(284) + 1
		}), allYes},
		{"30 seconds between two rounds", gap, allYes},
		{"30 seconds before the restart", edits(drop(roundsBetween(180, 210)), restartStarts(endOfRound(173)+30_000_000)), allYes},
		{"30 seconds after the restart", edits(drop(roundsBetween(220, 250)),
			change(theRestart, func(r *record.Restart) { r.Ready = at(250) - 30_000_000 })), allYes},
	})
}

func TestPastTheLimit(t *testing.T) {
	late := func(to float64) edit {
		return change(func(w record.Watch) bool { return w.Watch == 1 && w.T < at(to) },
			func(w *record.Watch) { w.T = at(to) })
	}
	refused(t, []hole{
		{"30 seconds and a bit between two rounds", edits(drop(roundsBetween(60, 89)),
			shifted(89, endOfRound(59)+30_000_001-at(89))), `without a round before round`},
		{"30 seconds and a bit before the restart", edits(drop(roundsBetween(180, 210)),
			restartStarts(endOfRound(173)+30_000_001)), `before the restart`},
		{"30 seconds and a bit after the restart", edits(drop(roundsBetween(220, 250)),
			change(theRestart, func(r *record.Restart) { r.Ready = at(250) - 30_000_001 })), `without a round before round`},
		{"a write ends as the restart starts", restartStarts(at(43)), `did not end before the restart`},
		{"the watch opens as the delete starts", late(41), `too late`},
		{"the watch opens as a write starts", change(eventAt(7), func(w *record.Watch) { w.T = at(3) }), `opened during`},
		{"the watch opens as a write ends", change(eventAt(7), func(w *record.Watch) { w.T = at(4) }), `opened during`},
		{"the second watch ends as the last round does", change(eventAt(285), func(w *record.Watch) {
			w.T = endOfRound(284)
		}), `watch 2 closed early`},
		{"no line of the second watch", drop(func(w record.Watch) bool { return w.Watch == 2 }), `watch 2 never opened`},
		{"only ghost updated after the delete", change(writeAt(42.5), func(w *record.Write) { w.Name = "ghost" }), `not updated`},
	})
}

func TestTheRestartHealsOnItsOwnWatch(t *testing.T) {
	o := good()
	edits(drop(eventAt(41.5)), readyAsTheRoundBegins())(&o)
	if got, want := Judge(o).Healed, (Healed{How: ByRestart, Round: roundNumber(250)}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestOnlyTheFirstRoundWrong(t *testing.T) {
	o := good()
	shows(8, record.HowList, "", state{keep: "10"}.list())(&o)
	if got, want := Judge(o).Healed, (Healed{How: Alone, Round: roundNumber(9)}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestTheReasonCountsFromOne(t *testing.T) {
	o := good()
	drop(eventAt(41.5))(&o)
	if reason := Judge(o).InOrder.Reason; !strings.HasPrefix(reason, "change 1 of the watch is MODIFIED keep") {
		t.Error(reason)
	}
}

// A round may begin in the microsecond the round before it ended.
func TestRoundsBackToBack(t *testing.T) {
	check(t, []row{{"round 9 right behind round 8", shifted(9, endOfRound(8)-at(9)), allYes}})
}
