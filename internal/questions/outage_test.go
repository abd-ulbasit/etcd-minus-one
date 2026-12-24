package questions

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func outage(what string, do func(*record.Outage)) edit {
	return change(func(o record.Outage) bool { return o.What == what }, do)
}

func putBack(do func(*record.Outage)) edit { return outage(record.WhatPutBackNow, do) }

// cleanRun is row 7 without the stops of etcd and without the pairs that ended them.
var cleanRun = edits(drop(func(record.Outage) bool { return true }), drop(func(a record.Answer) bool {
	return a.Round == 0 && (a.Start < at(15) || a.Start >= at(50) && a.Start < at(51))
}))

func TestOutages(t *testing.T) {
	pairGet := func(a record.Answer) bool { return a.Start == at(50) && a.Round == 0 }
	checkRows(t, []line{
		{"the clean run of row 7", 7, cleanRun, allYes},
		{"the break of row 7", 7, putBack(func(o *record.Outage) { o.What = record.WhatPutBackOld }), allYes},
		{"the pair that ends an outage does not show a confirmed write", 7,
			change(pairGet, func(a *record.Answer) { a.Objects = record.Objects{} }), verdicts{No, Yes, Yes}},
		{"the pair in the other order", 7, change(pairGet, func(a *record.Answer) { a.Start, a.End = at(50.15), at(50.18) }),
			allYes},
	})
	checkRefused(t, []unjudged{
		{"an answer asked during an outage", 7,
			insert(writeAt(41), answer(0, record.HowList, "", 47, record.Objects{})), `asked during it`},
		{"watch 1 closed in an outage", 7, edits(
			drop(func(w record.Watch) bool { return w.Watch == 1 && w.T > at(47) && w.Type != record.TypeClosed }),
			change(func(w record.Watch) bool { return w.Watch == 1 && w.T == at(211) },
				func(w *record.Watch) { w.T = at(47) })), `watch 1 closed early`},
		{"an outage of 61 seconds", 7, outage(record.WhatCopy, func(o *record.Outage) { o.Start = o.Ready - 61_000_000 }),
			`more than 60 seconds`},
		{"no get and list at its end", 7, drop(lone(50.1)), `no get and list`},
		{"two gets at its end", 7, change(lone(50.1), func(a *record.Answer) {
			a.How, a.Name, a.Objects = record.HowGet, "ghost", record.Objects{}
		}), `no get and list`},
		{"only one answer after it", 7, drop(func(a record.Answer) bool { return a.Start >= at(50.05) }), `no get and list`},
		{"the get of the pair is in a round", 7, change(pairGet, func(a *record.Answer) { a.Round = 40 }), `no get and list`},
		{"the list of the pair is in a round", 7, change(lone(50.1), func(a *record.Answer) { a.Round = 40 }), `no get and list`},
		{"an outage in a row without one", 1, insert(writeAt(41),
			record.Outage{What: record.WhatCopy, Start: at(10), Ready: at(14)}), `does not stop etcd like this`},
		{"only the copy", 7, drop(func(o record.Outage) bool { return o.What != record.WhatCopy }),
			`does not stop etcd like this`},
		{"a write under way during it", 7, change(writeAt(41), func(w *record.Write) { w.Start, w.End = at(44), at(46) }),
			`under way during it`},
		{"etcd put back before the create ended", 7,
			change(writeAt(41), func(w *record.Write) { w.Start, w.End = at(50.3), at(50.4) }), `before the create`},
	})
}

// What a whole run cannot reach is asked directly.
func TestOutageOnTheLimit(t *testing.T) {
	const ready = int64(100_000_000)
	pair := []record.Answer{
		{Start: ready, End: ready, How: record.HowGet},
		{Start: ready, End: ready, How: record.HowList},
	}
	for name, c := range map[string]struct {
		start, ready, ended, restart int64
		ok                           bool
	}{
		"60 seconds":                   {ready - longestOutage, ready, 0, ready, true},
		"60 seconds and a bit":         {ready - longestOutage - 1, ready, 0, ready, false},
		"of no length":                 {ready, ready, 0, ready, true},
		"ready before it starts":       {ready + 1, ready, 0, ready, false},
		"starts as the one before":     {ready - 5, ready, ready - 5, ready, true},
		"starts during the one before": {ready - 5, ready, ready - 4, ready, false},
		"ends after the restart":       {ready - 5, ready, 0, ready - 1, false},
	} {
		r := &run{answers: pair, restart: record.Restart{Start: c.restart}}
		err := r.checkOutage(record.Outage{Start: c.start, Ready: c.ready}, c.ended)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The time before a stop counts like the time before the restart, and the time inside does not.
func TestGapsAroundAnOutage(t *testing.T) {
	for stop, because := range map[float64]string{30: "", 30.000001: "before etcd was stopped"} {
		r := &run{restart: record.Restart{Start: at(90), Ready: at(95)},
			outages: []record.Outage{{Start: at(stop), Ready: at(60)}},
			rounds:  []round{{number: 1, start: at(0), end: at(0)}, {number: 2, start: at(90) - 30_000_000, end: at(61)}}}
		r.rounds = append(r.rounds, round{number: 3, start: at(96), end: at(96)})
		got := ""
		if err := r.checkGaps(); err != nil {
			got = err.Error()
		}
		if (because == "") != (got == "") || !strings.Contains(got, because) {
			t.Errorf("stopped at %v: %q", stop, got)
		}
	}
}

// An answer or a write that ends as the stop begins, or starts as it ends, is not during it.
func TestBesideAnOutage(t *testing.T) {
	stop := record.Outage{Start: 100, Ready: 200}
	pair := []record.Answer{{Start: 200, End: 210, How: record.HowList}, {Start: 200, End: 210, How: record.HowGet}}
	r := &run{restart: record.Restart{Start: 1000},
		answers: append([]record.Answer{{Start: 90, End: 100, How: record.HowList}}, pair...),
		writes:  []record.Write{{Start: 90, End: 100}, {Start: 200, End: 220}}}
	if err := r.checkOutage(stop, 0); err != nil {
		t.Error(err)
	}
}

// Row 7 wants the outages in their order, and a second one may not start before the first ended.
func TestOutagesInOrder(t *testing.T) {
	r := &run{row: rows.All()[6], restart: record.Restart{Start: 1000},
		answers: []record.Answer{{Start: 200, End: 200, How: record.HowList}, {Start: 200, End: 200, How: record.HowGet}},
		outages: []record.Outage{{What: record.WhatCopy, Start: 100, Ready: 200},
			{What: record.WhatPutBackNow, Start: 150, Ready: 200}}}
	if err := r.checkOutages(); err == nil {
		t.Error("accepted")
	}
}
