package cluster

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// In row 7 the copy is made in the stop from 10 to 15, count is updated from 20 to 24, and the
// copy is put back in the stop from 40 to 50. So those updates are what the copy lacks.

// after is a write of another program that begins once the copy is back, at this number. It is
// under way while the steps' answers are read, and only an answer that is made to show it does.
func after(resource, name string, version int) change {
	return change{resource: resource, name: name, asked: 60, effect: 5000, confirmed: 5001, version: version}
}

// showingAll shows count or ghost with all its marks at a version.
func showingAll(o target, version int) edit { return showAs(o.name, version, o.marks...) }

func TestRow7AfterThePutBack(t *testing.T) {
	count := target{row: row7, resource: cms, name: "count", marks: []string{"w1", "w2", "w3", "w4", "w5", "w6"}}
	base := build(t, row7())
	created := versionOf(t, base, cms, "count", 3)
	lost := versionOf(t, base, cms, "count", 24)
	lostBefore := versionOf(t, base, cms, "count", 23)
	cases := []struct {
		name  string
		extra []change
		show  edit
		want  verdict
	}{
		{"a version from before the copy", nil, showingAll(count, created), N},
		{"the copy as it was", nil, showAs("count", created, "w1"), N},
		{"the version of the lost write itself", nil, showingAll(count, lost), Y},
		{"a version from after, higher than the lost one", []change{after(cms, "count", lost+5)},
			showingAll(count, lost+5), N},
		{"a version from after, lower", []change{after(cms, "count", lost-5)}, showingAll(count, lost-5), N},
		{"a mark missing after it", []change{after(cms, "count", lost+5)},
			showAs("count", lost+5, "w1"), N},
		{"the same number twice", []change{after(cms, "count", lost)}, showingAll(count, lost), C},
		// Both writes with this number lack something, so the "no" is certain.
		{"the same number twice, both wrong", []change{after(cms, "count", lostBefore)},
			showingAll(count, lostBefore), N},
		{"the same number twice, and a mark missing", []change{after(cms, "count", lost)},
			showAs("count", lost, "w1"), N},
	}
	for _, c := range cases {
		s := row7()
		s.changes = append(s.changes, c.extra...)
		// The answers of the steps are all asked after the put back.
		for step := range steps {
			for _, where := range []place{beforeList, oneGet, afterList} {
				made := build(t, s)
				made.tamper(t, step, where, cms, "count", c.show)
				// Only this step is looked at: with a number given twice, the right answers of the
				// others cannot be judged either.
				if got := made.judge().Steps[step].Confirmed; got.Verdict != c.want {
					t.Errorf("%s in %s of step %d: %+v", c.name, where, step+1, got)
				}
			}
		}
	}
}

// The right answers show the version of the last lost write. Once another write has that number
// too, none of them can be judged.
func TestRow7NumberTwiceInRightAnswers(t *testing.T) {
	base := build(t, row7())
	s := row7()
	s.changes = append(s.changes, after(cms, "count", versionOf(t, base, cms, "count", 24)))
	if got := verdicts(build(t, s).judge()); got != [steps]verdict{C, C, C} {
		t.Fatal(got)
	}
}

// What the copy does not lack may be written after it: keep was last written before the copy.
func TestRow7AnObjectTheCopyHas(t *testing.T) {
	later := after(pods, "keep", 900)
	s := row7()
	s.changes = append(s.changes, later)
	m := build(t, s)
	for step := range steps {
		m.tamper(t, step, oneGet, pods, "keep", showAs("keep", 900, "w1"))
	}
	if got := verdicts(m.judge()); got != only(0, Y) {
		t.Fatalf("%+v", m.judge().Steps)
	}
}

// The twin puts back a copy made in the second stop, which lacks nothing, and a clean run none.
func TestRow7NothingLost(t *testing.T) {
	base := build(t, row7())
	lost := versionOf(t, base, cms, "count", 24)
	for name, s := range map[string]script{"twin": row7Twin(), "clean": {number: 7, changes: row7().changes}} {
		s.changes = append(s.changes, after(cms, "count", lost+5))
		m := build(t, s)
		m.tamper(t, 0, oneGet, cms, "count", showAs("count", lost+5, "w1", "w2", "w3", "w4", "w5", "w6"))
		if got := verdicts(m.judge()); got != only(0, Y) {
			t.Errorf("%s: %+v", name, m.judge().Steps)
		}
	}
}

// Which write the copy lacks, which was written after it and which was under way, to the
// microsecond.
func TestOlderCopyAtTheEdges(t *testing.T) {
	outages := []record.Outage{{What: record.WhatCopy, Start: 100, Ready: 110},
		{What: record.WhatPutBackOld, Start: 200, Ready: 210}}
	write := func(asked, confirmed int64) []written {
		return []written{{Write: Write{Asked: asked, Confirmed: confirmed}}}
	}
	r := &run{outages: outages}
	lacks := map[int64]bool{100: false, 101: true, 199: true, 200: false}
	for asked, want := range lacks {
		if got := r.lacksAWrite(write(asked, asked+1)); got != want {
			t.Errorf("asked at %d: lacks %v", asked, got)
		}
	}
	for asked, want := range map[int64]bool{199: false, 200: false, 201: true} {
		if got := r.afterPutBack(write(asked, 300)[0]); got != want {
			t.Errorf("asked at %d: after %v", asked, got)
		}
	}
	// asked and confirmed of a write, and when the answer came back.
	cases := []struct {
		asked, confirmed, end int64
		want                  bool
	}{
		{90, 99, 500, false}, {90, 100, 500, true}, {110, 120, 500, true}, {111, 120, 500, false},
		{190, 199, 500, false}, {190, 200, 500, true}, {210, 220, 500, true}, {211, 220, 500, false},
		// An answer that was here before the stop began is judged as ever.
		{105, 106, 99, false}, {105, 106, 100, true}, {205, 206, 199, false}, {205, 206, 200, true},
	}
	for _, c := range cases {
		if got := r.underWayAtAStop(write(c.asked, c.confirmed), c.end); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
	// The twin puts back a copy that lacks nothing, and a clean run none.
	twin := []record.Outage{outages[0], {What: record.WhatPutBackNow, Start: 200, Ready: 210}}
	for name, r := range map[string]*run{"the twin": {outages: twin}, "no outage": {}} {
		if r.lacksAWrite(write(150, 160)) || r.afterPutBack(write(250, 260)[0]) ||
			r.underWayAtAStop(write(105, 106), 500) {
			t.Errorf("%s: nothing was lost and nothing is unknown", name)
		}
	}
}

// A write of the object half a second after a stop began: from there on nothing can be said of it.
// A "no" that holds either way stays.
func TestRow7WriteAtAStop(t *testing.T) {
	for name, asked := range map[string]float64{"the first stop": 10.5, "the second": 40.5} {
		s := row7()
		s.changes = append(s.changes, theirs(cms, "count", asked))
		m := build(t, s)
		if got := verdicts(m.judge()); got != [steps]verdict{C, C, C} {
			t.Errorf("%s: %+v", name, m.judge().Steps)
		}
		for _, plant := range []edit{gone, dropMark("w2")} {
			m = build(t, s)
			m.tamper(t, 1, oneGet, cms, "count", plant)
			if got := verdicts(m.judge()); got != [steps]verdict{C, N, C} {
				t.Errorf("%s, a certain no: %+v", name, m.judge().Steps)
			}
		}
	}
}
