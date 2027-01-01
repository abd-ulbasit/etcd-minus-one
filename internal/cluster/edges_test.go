package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// keep is written at 1030 between the stops, and once the copy is back at 980, confirmed. An
// answer that still shows 1030 lacks the write at 980. The answers of the model that show 980 are
// not right either, so the one answer is looked at alone.
func TestRow7LaterWriteWithALowerNumber(t *testing.T) {
	lost, later := theirs(pods, "keep", 30), theirs(pods, "keep", 60)
	lost.version, later.version = 1030, 980
	s := row7()
	s.changes = append(s.changes, lost, later)
	m := build(t, s)
	r, err := readRunOf(m)
	if err != nil {
		t.Fatal(err)
	}
	shown := showAs("keep", 1030, "w1")(nil)
	// Once in each step.
	for _, asked := range roundOfStep {
		if got := r.judgeObject(id{pods, "keep"}, at(asked), at(asked+0.1), shown); got.Verdict != N {
			t.Errorf("at %v: %+v", asked, got)
		}
	}
}

// Only the lists of the Pods are wrong, in every round up to the restart. No round of step 1 is
// right, so there is no time from which all were.
func TestRightFromIsByRounds(t *testing.T) {
	m := build(t, row1())
	for i := range m.rounds {
		if m.rounds[i].Start < at(400) {
			m.rounds[i].Before.Pods.Items = nil
		}
	}
	if got := m.judge().Steps[0]; got.Confirmed.Verdict != N || got.RightFrom != 0 {
		t.Errorf("%+v", got)
	}
}

// Somebody else removes an object that we wrote and makes it again: the marks it must have are not
// known. One of our own deletes is not somebody else's.
func TestOurObjectRemovedByOthers(t *testing.T) {
	again := func() script {
		s := row1()
		s.changes = append(s.changes, removal(pods, "keep", 20), theirs(pods, "keep", 21))
		return s
	}
	report := build(t, again()).judge()
	if got := verdicts(report); got != [steps]verdict{C, C, C} {
		t.Fatalf("%+v", report.Steps)
	}
	// Removed and not made again: not shown is not a "yes" either.
	s := row1()
	s.changes = append(s.changes, removal(pods, "keep", 20))
	if got := verdicts(build(t, s).judge()); got != [steps]verdict{C, C, C} {
		t.Error(got)
	}
	deleteOf := func(m *made) {
		m.requests = append(m.requests, record.Request{Start: at(20), End: at(20.2), Who: "one", Op: record.OpDelete,
			Resource: pods, Name: "keep", OK: true})
	}
	m := build(t, again())
	deleteOf(m)
	report = m.judge()
	for step, got := range report.Steps {
		// The marks of before the delete are not wanted, and the model shows none of them.
		if got.Confirmed.Verdict != Y {
			t.Errorf("we deleted it: step %d: %+v", step+1, got.Confirmed)
		}
	}
	// We deleted it once and somebody removed it once more.
	s = again()
	s.changes = append(s.changes, removal(pods, "keep", 22))
	m = build(t, s)
	deleteOf(m)
	if got := verdicts(m.judge()); got != [steps]verdict{C, C, C} {
		t.Error(got)
	}
}

// Before the removal was asked, the object is judged as ever.
func TestRemovedByOthersAtTheEdge(t *testing.T) {
	key := id{pods, "a"}
	r := &run{history: map[id][]written{}, ours: map[id][]record.Write{key: {{Op: record.OpCreate}}}}
	if err := r.addWrites([]Write{writeOf("10", 100, 200, true)}); err != nil {
		t.Fatal(err)
	}
	if r.removedByOthers(key, 100) || !r.removedByOthers(key, 101) {
		t.Error("from the removal on")
	}
	delete(r.ours, key)
	if r.removedByOthers(key, 500) {
		t.Error("not an object of ours")
	}
}

// A Pod that a list shows and that no write knows.
func TestShownPodThatNoWriteKnows(t *testing.T) {
	m := build(t, row1())
	m.tamper(t, 0, beforeList, pods, "stray", showAs("stray", 5))
	if got := verdicts(m.judge()); got != only(0, C) {
		t.Errorf("%+v", m.judge().Steps)
	}
}

// A wrong answer in a step that has a hole is not told as a "no".
func TestHoleAndWrongAnswer(t *testing.T) {
	m := build(t, row1())
	m.tamper(t, 1, oneGet, sets, "web", gone)
	m.without(522, 562)
	wantHoles(t, "both", m, "", noRound)
}

// An answer belongs to the step in which it was asked, not the one in which it was here.
func TestAnswerAcrossTwoSteps(t *testing.T) {
	m := build(t, row1())
	rd := m.roundAt(397)
	// The round ends as the restart of the API server begins: that moment is of step 2.
	rd.End, rd.Gets[0].End = at(400), at(400)
	editGet(&rd.Gets[0], gone)
	if got := verdicts(m.judge()); got != only(0, N) {
		t.Errorf("%+v", m.judge().Steps)
	}
}

// The rule of the marks is told what we asked for: a create, then an update, and the numbers.
func TestOpAndVersionForTheMarks(t *testing.T) {
	key := id{cms, "x"}
	create := func(start float64, mark, version string) record.Request {
		return record.Request{Start: at(start), End: at(start + 0.2), Who: "one", Op: record.OpCreate, Resource: cms,
			Name: "x", Mark: mark, OK: true, Version: version}
	}
	update := create(10, "w2", "20")
	update.Op = record.OpUpdate
	remove := record.Request{Start: at(20), End: at(30), Who: "one", Op: record.OpDelete, Resource: cms, Name: "x",
		OK: true}
	history := []Write{{cms, "x", "10", at(5), at(5.2), false}, {cms, "x", "20", at(10), at(10.2), false},
		{cms, "x", "30", at(20), at(30), true}, {cms, "x", "40", at(21), at(31), false}}
	m := build(t, row1())
	m.writes = append(m.writes, history...)
	again := create(21, "w3", "40")
	again.End = at(31)
	m.requests = append(m.requests, create(5, "w1", "10"), update, remove, again)
	r, err := readRunOf(m)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		at      float64
		version string
		marks   []string
		want    verdict
	}{
		{"created and updated", 15, "20", []string{"w1", "w2"}, Y},
		{"the update without the mark of the create", 15, "20", []string{"w2"}, N},
		// The delete and the create after it are under way.
		{"the old one without the update's mark", 25, "20", []string{"w1"}, N},
		{"the new one", 25, "40", []string{"w3"}, Y},
	}
	for _, c := range cases {
		shown := &record.Object{Name: "x", Version: c.version, Marks: c.marks}
		if got := r.judgeObject(key, at(c.at), at(c.at+1), shown); got.Verdict != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// The lines of a file need not be in the order of their times: the first request begins step 1,
// and the wait of 30 seconds is from the answer to the last.
func TestFirstAndLastRequestInAnyOrder(t *testing.T) {
	s := row1()
	s.changes = append(s.changes, ours(pods, "late", "w1", 12))
	m := build(t, s)
	slices.Reverse(m.requests)
	// A wrong answer right after the first request.
	editGet(&m.roundAt(2).Gets[0], func(*record.Object) *record.Object { return nil })
	m.roundAt(7).Before.Objects.Items = nil
	if got := verdicts(m.judge()); got != only(0, N) {
		t.Errorf("the first: %+v", m.judge().Steps)
	}
	// A get that fails 29 seconds after the last request, which is answered at 12.2.
	m = build(t, s)
	slices.Reverse(m.requests)
	fail(m, at(41.2), at(41.3))
	if got := verdicts(m.judge()); got != only(0, Y) {
		t.Errorf("the last: %+v", m.judge().Steps)
	}
}

// The pairs are matched to the outages by what they name, not by their number alone.
func TestPairOfAnotherOutage(t *testing.T) {
	m := build(t, row7())
	m.pairs[1].Outage = record.WhatCopy
	wantHoles(t, "two pairs of the copy", m, "not one each", "not one each", "not one each")
}

// A get or list lies in its round and does not end before it starts. Those of a pair are in none.
func TestAnswerTimes(t *testing.T) {
	const back = "times go back"
	parts := map[string]func(*record.Round) *record.Asked{
		"the pods before": func(rd *record.Round) *record.Asked { return &rd.Before.Pods.Asked },
		"the pods after":  func(rd *record.Round) *record.Asked { return &rd.After.Pods.Asked },
		"the objects":     func(rd *record.Round) *record.Asked { return &rd.Before.Objects.Asked },
		"a get":           func(rd *record.Round) *record.Asked { return &rd.Gets[1].Asked },
	}
	cases := []struct {
		name       string
		start, end int64
		refused    bool
	}{
		{"the whole round", at(72), at(72.9), false},
		{"ends as it starts", at(72.5), at(72.5), false},
		{"ends before it starts", at(72.5), at(72.5) - 1, true},
		{"starts before its round", at(72) - 1, at(72.5), true},
		{"ends after its round", at(72.5), at(72.9) + 1, true},
	}
	for part, asked := range parts {
		for _, c := range cases {
			m := build(t, row1())
			a := asked(m.roundAt(72))
			a.Start, a.End = c.start, c.end
			if _, err := readRunOf(m); (err != nil) != c.refused || err != nil && !strings.Contains(err.Error(), back) {
				t.Errorf("%s %s: %v", part, c.name, err)
			}
		}
	}
	for _, part := range []func(*record.Pair) *record.Asked{
		func(p *record.Pair) *record.Asked { return &p.List.Asked },
		func(p *record.Pair) *record.Asked { return &p.Get.Asked },
	} {
		for extra, refused := range []bool{false, true} {
			m := build(t, row7())
			a := part(&m.pairs[1])
			a.End = a.Start - int64(extra)
			if _, err := readRunOf(m); (err != nil) != refused {
				t.Errorf("a pair, %d before: %v", extra, err)
			}
		}
	}
}

// The time from which all were right is looked for by rounds, the pairs among them.
func TestRightFromWithAPair(t *testing.T) {
	m := build(t, row7())
	m.tamper(t, 1, pairGet, pods, "keep", gone)
	// The next round with answers begins at 52.
	if got := m.judge().Steps[0].RightFrom; got != at(52) {
		t.Errorf("right from %d", got)
	}
}

// A get asked at the very moment the restart of the API server begins is of step 2, and the rest of
// its round, which ends then, is of step 1, in whatever order the round has them.
func TestRoundAcrossTwoSteps(t *testing.T) {
	m := build(t, row1())
	m.restarts[0].Start = at(397.9)
	get := &m.roundAt(397).Gets[1]
	get.Start, get.End = at(397.9), at(397.9)
	editGet(get, gone)
	if got := verdicts(m.judge()); got != only(1, N) {
		t.Errorf("%+v", m.judge().Steps)
	}
}
