package questions

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

type hole struct {
	name    string
	edit    edit
	because string // part of the reason, so that each rule is seen to do its own work
}

func refused(t *testing.T, holes []hole) {
	for _, h := range holes {
		t.Run(h.name, func(t *testing.T) {
			report := Judge(edited(h.edit))
			if got := judged(report); got != cannot || !strings.Contains(report.Confirmed.Reason, h.because) {
				t.Errorf("want cannot judge because %q, got %+v", h.because, report)
			}
		})
	}
}

func failAnswer(a *record.Answer) { a.OK, a.Objects, a.Error = false, record.Objects{}, "refused" }

// Each of these has nothing to check somewhere, so no question may be answered.
func TestMissingRounds(t *testing.T) {
	refused(t, []hole{
		{"no full round before the delete", drop(roundsBetween(0, 41)), `before the delete`},
		{"no quiet round before the delete", drop(roundsBetween(34, 41)), `before the delete`},
		{"no full round in the quiet time after the delete", drop(roundsBetween(73, 210)), `quiet time after the delete`},
		{"no full round after the restart", drop(roundsBetween(220, 999)), `after the restart`},
		{"a round without a get", drop(in(60, record.HowGet, "ghost")), `0 of "get ghost"`},
		{"a round without the list", drop(in(60, record.HowList, "")), `0 of "list "`},
		{"a round with two lists", insert(in(60, record.HowList, ""),
			answer(roundNumber(60), record.HowList, "", 60.3, after.list())), `2 of "list "`},
		{"30 seconds without a round", drop(roundsBetween(60, 90)), `without a round before round`},
		{"30 seconds without a round before the restart", drop(roundsBetween(180, 210)), `without a round before the restart`},
		{"30 seconds without a round after the restart", drop(roundsBetween(220, 251)), `without a round before round`},
		{"a round during the restart", change(in(203, record.HowList, ""), func(a *record.Answer) { a.End = at(215) }), `during the restart`},
	})
}

func TestFailures(t *testing.T) {
	refused(t, []hole{
		{"a write failed", change(writeAt(42.5), func(w *record.Write) { w.OK, w.Version, w.Error = false, "", "refused" }), `the update of keep failed`},
		{"a get failed", change(in(60, record.HowGet, "keep"), failAnswer), `a get failed`},
		{"a list outside the rounds failed", change(lone(5), failAnswer), `a list failed`},
		{"a page failed and had not expired", change(lone(5), func(a *record.Answer) {
			failAnswer(a)
			a.How, a.Page, a.Expired = record.HowPage, 2, new(bool)
		}), `a page failed`},
		{"an answer shows ghost twice", shows(80, record.HowList, "",
			append(state{ghost: "11"}.list(), record.Object{Name: "ghost", Version: "11"})), `shows ghost twice`},
		{"an answer shows an object twice", shows(80, record.HowList, "", append(after.list(), after.list()...)), `shows keep twice`},
		{"a get shows another object", shows(80, record.HowGet, "keep", get("ghost", "11")), `a get of keep`},
	})
}

func TestWatches(t *testing.T) {
	first, second := eventAt(7), eventAt(223)
	refused(t, []hole{
		{"the watch closed early", edits(drop(eventAt(205)), change(eventAt(211), func(w *record.Watch) { w.T = at(100) })),
			`watch 1 closed early`},
		{"the watch never closed", drop(eventAt(211)), `had not closed when watch 2 opened`},
		{"the watch closed after the second one opened", change(eventAt(211), func(w *record.Watch) { w.T = at(230) }),
			`had not closed when watch 2 opened`},
		{"an event after the watch closed", insert(eventAt(211), event(1, record.TypeBookmark, "", "13", 212)),
			`BOOKMARK after its CLOSED`},
		{"an event after the second watch closed", insert(eventAt(285), event(2, record.TypeBookmark, "", "13", 286)),
			`BOOKMARK after its CLOSED`},
		{"the watch had an error early", insert(eventAt(42.9), event(1, record.TypeError, "", "", 100)), `watch 1 closed early: ERROR`},
		{"the second watch closed early", change(eventAt(285), func(w *record.Watch) { w.T = at(250) }), `watch 2 closed early`},
		{"the watch opened twice", insert(first, open(1, "11", 7, before)), `watch 1 opened twice`},
		{"the second watch opened twice", insert(second, open(2, "13", 223, after)), `watch 2 opened twice`},
		{"the watch never opened", drop(first), `before its OPEN`},
		{"the second watch never opened", drop(second), `watch 2 has a CLOSED before`},
		{"the watch opened too late", change(func(w record.Watch) bool { return w.Watch == 1 && w.T < at(44) },
			func(w *record.Watch) { w.T = at(44) }), `too late`},
		{"the watch opened during a write", change(first, func(w *record.Watch) { w.T = at(3.5) }), `opened during the create`},
		{"the watch opened after the first round", change(first, func(w *record.Watch) { w.T = at(9) }), `began before watch 1`},
		{"the second watch opened before the restart was over", change(second, func(w *record.Watch) { w.T = at(215) }), `before the restart was over`},
		{"the second watch opened after the first round", change(second, func(w *record.Watch) { w.T = at(230) }), `began before watch 2`},
		{"an event before the OPEN", change(eventAt(40.5), func(w *record.Watch) { w.T = at(6) }), `times go back on watch 1`},
		{"a type nobody knows", change(eventAt(40.5), func(w *record.Watch) { w.Type = "MOVED" }), `unknown type`},
		{"a watch that does not exist", change(eventAt(40.5), func(w *record.Watch) { w.Watch = 4 }), `is not 1`},
	})
}

func TestTimesGoBack(t *testing.T) {
	refused(t, []hole{
		{"a change seen before its write began", change(eventAt(41.5), func(w *record.Watch) { w.T = at(40.6) }),
			`before that write began`},
		{"an update seen before its write began", change(eventAt(42.9), func(w *record.Watch) { w.T = at(42.2) }),
			`before that write began`},
		{"a create seen before its write began",
			createdAgain(event(1, record.TypeAdded, "ghost", "15", 43.35)), `before that write began`},
		// A delete has no version, so this may also be a change that nobody asked for.
		{"a delete seen early, and again in its turn",
			insert(eventAt(7), event(1, record.TypeDeleted, "ghost", "12", 20)), `or for a delete a change nobody asked for`},
		{"answers of one round overlap", change(in(60, record.HowGet, "ghost"), func(a *record.Answer) { a.Start = at(60.05) }),
			`times go back in round`},
		{"a write ends before it starts", change(writeAt(1), func(w *record.Write) { w.End = at(0.5) }), `ends before it starts`},
		{"a write starts before the last one ended", change(writeAt(3), func(w *record.Write) { w.Start = at(1.5) }), `before the write before it ended`},
		{"an answer ends before it starts", change(lone(5), func(a *record.Answer) { a.End = at(4) }), `before it starts`},
		{"a round starts before the last one ended", change(in(60, record.HowGet, "keep"), func(a *record.Answer) { a.Start = at(59) }), `times go back in round`},
		{"a round number comes back", change(roundsBetween(60, 61), func(a *record.Answer) { a.Round = 3 }), `comes after round`},
		{"a watch goes back", change(eventAt(42.9), func(w *record.Watch) { w.T = at(41) }), `times go back on watch 1`},
		{"the restart is ready before it starts", change(theRestart, func(r *record.Restart) { r.Ready = at(209) }), `the restart is ready before`},
	})
}

func TestNotARunB(t *testing.T) {
	refused(t, []hole{
		{"an empty file", func(o *record.Observation) { o.Lines = nil }, `0 restart lines`},
		{"a file of run A", func(o *record.Observation) { o.Run.Part = record.PartA }, `of part "A"`},
		{"no restart", drop(theRestart), `0 restart lines`},
		{"two restarts", insert(theRestart, record.Restart{Start: at(210), Ready: at(220)}), `2 restart lines`},
		{"no delete", drop(writeAt(41)), `never deleted`},
		{"no update after the delete", drop(writeAt(42.5)), `not updated`},
		{"no create", drop(writeAt(1)), `not both created`},
		{"a create without a version", change(writeAt(1), func(w *record.Write) { w.Version = "" }), `has no version`},
		{"an update without a version", change(writeAt(42.5), func(w *record.Write) { w.Version = "" }), `has no version`},
		{"ghost not created first", change(writeAt(3), func(w *record.Write) { w.Op = record.OpUpdate }), `not both created`},
		{"keep updated only before the delete",
			edits(drop(writeAt(42.5)), insert(writeAt(3), write(record.OpUpdate, "keep", "12", 4.5, 4.8))), `not updated`},
		{"a write after the restart", insert(theRestart, write(record.OpUpdate, "keep", "20", 222, 222.5)), `did not end before the restart`},
	})
}

// A file cut off before the first list after the restart is never judged. A longer cut can be
// answered. Those are refused before they get here: internal/record wants the end line.
func TestEveryShortFile(t *testing.T) {
	whole := draft()
	first := 0
	for i, line := range whole.Lines {
		if a, ok := line.(record.Answer); ok && a.Start >= at(224) && a.How == record.HowList {
			first = i
			break
		}
	}
	for length := range first {
		// Cut first, so that the second client is whole and only the cut is missing.
		o := edited(func(o *record.Observation) { o.Lines = o.Lines[:length] })
		if got := judged(Judge(o)); got != cannot {
			t.Fatalf("the first %d lines: %v", length, got)
		}
	}
}
