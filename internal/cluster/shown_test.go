package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// listing changes how a list of the Pods shows one Pod.
type listing func(record.Pods) record.Pods

func asShown(record.Pods) listing { return nil }

func phase(name, phase string) listing {
	return func(items record.Pods) record.Pods {
		items = slices.Clone(items)
		for i := range items {
			if items[i].Name == name {
				items[i].Phase = phase
			}
		}
		return items
	}
}

func unlisted(name string) listing {
	return func(items record.Pods) record.Pods {
		return slices.DeleteFunc(slices.Clone(items), func(p record.Pod) bool { return p.Name == name })
	}
}

func listedAs(name, uid string) listing {
	return func(items record.Pods) record.Pods {
		items = slices.Clone(items)
		for i := range items {
			if items[i].Name == name {
				items[i].UID = uid
			}
		}
		return items
	}
}

// seen is what a round shows of the node and the lists. A nil part stays as it was.
type seen struct {
	before, after listing
	node          onNode
	unfound       string // the Pod that its get finds no more
}

func (s seen) in(rd *record.Round) {
	if s.before != nil {
		rd.Before.Pods.Items = s.before(rd.Before.Pods.Items)
	}
	if s.after != nil {
		rd.After.Pods.Items = s.after(rd.After.Pods.Items)
	}
	if s.node != nil {
		rd.Node.Items = s.node(slices.Clone(rd.Node.Items))
	}
	if s.unfound != "" {
		rd.Gets = slices.Clone(rd.Gets)
		i := slices.IndexFunc(rd.Gets, func(g record.Get) bool { return g.Resource == pods && g.Name == s.unfound })
		setGet(&rd.Gets[i], nothing)
	}
}

func bothLists(l listing, node onNode) seen { return seen{before: l, after: l, node: node} }

// nowhere is a Pod that neither list nor its get shows.
func nowhere(name string, node onNode) seen {
	return seen{before: unlisted(name), after: unlisted(name), node: node, unfound: name}
}

// reader is row 4's Pod: the node may lack it without a hole.
func lacking(name string) seen { return seen{node: withoutPod(name)} }

// agreeing runs row 4 with these rounds changed, and gives the answers to question 6.
func agreeing(t *testing.T, changes map[float64]seen) Report {
	t.Helper()
	m := build(t, row4())
	m.getNothing("stray")
	for second, s := range changes {
		s.in(m.roundAt(second))
	}
	return m.judge()
}

// Shown as running or not, and running or not, and the lists that differ: each over two rounds.
func TestShownAndRunning(t *testing.T) {
	gone := withoutPod("reader")
	cases := map[string]struct {
		s    seen
		want verdict
	}{
		"shown and runs":                 {seen{}, Y},
		"shown, does not run":            {lacking("reader"), N},
		"not in the lists, runs":         {nowhere("reader", nil), N},
		"not in them, does not run":      {nowhere("reader", gone), Y},
		"lists differ, runs":             {seen{before: unlisted("reader")}, Y},
		"lists differ, does not run":     {seen{before: unlisted("reader"), node: gone}, Y},
		"the other way, runs":            {seen{after: unlisted("reader")}, Y},
		"the other way, not running":     {seen{after: unlisted("reader"), node: gone}, Y},
		"one Pending, runs":              {seen{before: phase("reader", record.PhasePending)}, Y},
		"one Pending, does not run":      {seen{after: phase("reader", record.PhasePending), node: gone}, Y},
		"another UID on the node":        {seen{node: editPod("reader", func(p *record.NodePod) { p.UID = "u-x" })}, N},
		"lists of two UIDs, one runs":    {seen{before: listedAs("reader", "u-x")}, Y},
		"lists of two UIDs, none runs":   {seen{before: listedAs("reader", "u-x"), node: gone}, Y},
		"a sandbox with nothing running": {seen{node: exited("reader")}, N},
	}
	for _, phaseOf := range []string{record.PhasePending, record.PhaseSucceeded, record.PhaseFailed, record.PhaseUnknown} {
		cases[phaseOf+", runs"] = struct {
			s    seen
			want verdict
		}{bothLists(phase("reader", phaseOf), nil), N}
		cases[phaseOf+", does not run"] = struct {
			s    seen
			want verdict
		}{bothLists(phase("reader", phaseOf), gone), Y}
	}
	for name, c := range cases {
		for step, second := range roundOfStep {
			got := agreeing(t, map[float64]seen{second: c.s, second + 5: c.s})
			if agreesVerdicts(got) != only(step, c.want) {
				t.Errorf("%s in step %d: %+v", name, step+1, got.Steps[step].Agrees)
			}
		}
	}
}

// A difference counts when two rounds in a row of the same step show it for the same Pod.
func TestTwoRoundsInARow(t *testing.T) {
	reader, stray := lacking("reader"), seen{node: extra("stray", "w1")}
	cases := []struct {
		name    string
		changes map[float64]seen // by how far from the round of the step
		want    verdict
	}{
		{"one round", map[float64]seen{0: reader}, Y},
		{"two in a row", map[float64]seen{0: reader, 5: reader}, N},
		{"two rounds, two Pods", map[float64]seen{0: reader, 5: stray}, Y},
		{"a right one between", map[float64]seen{0: reader, 10: reader}, Y},
		{"a stray Pod twice", map[float64]seen{0: stray, 5: stray}, N},
	}
	for _, c := range cases {
		for step, second := range roundOfStep {
			changes := map[float64]seen{}
			for by, s := range c.changes {
				changes[second+by] = s
			}
			got := agreeing(t, changes)
			if agreesVerdicts(got) != only(step, c.want) {
				t.Errorf("%s in step %d: %+v", c.name, step+1, got.Steps[step].Agrees)
			}
		}
	}
}

// The last round of a step that alone shows a difference leaves it open.
func TestLastRoundOfAStep(t *testing.T) {
	reader := lacking("reader")
	for step, last := range []float64{397, 797, 1197} {
		cases := []struct {
			name    string
			changes []float64
			want    verdict
		}{
			{"the last alone", []float64{last}, C},
			{"the last two", []float64{last - 5, last}, N},
			{"the last, and two earlier", []float64{last - 50, last - 45, last}, N},
			{"the last but one", []float64{last - 5}, Y},
		}
		for _, c := range cases {
			changes := map[float64]seen{}
			for _, second := range c.changes {
				changes[second] = reader
			}
			got := agreeing(t, changes)
			if agreesVerdicts(got) != only(step, c.want) {
				t.Errorf("%s in step %d: %+v", c.name, step+1, got.Steps[step].Agrees)
			}
		}
	}
	// The same Pod in the last round of one step and the first of the next is not two in a row.
	for step, last := range []float64{397, 797} {
		got := agreeing(t, map[float64]seen{last: reader, last + 5: reader})
		if agreesVerdicts(got) != only(step, C) {
			t.Errorf("across steps %d: %+v", step+1, got.Steps)
		}
	}
}

// A "no" of get and list is not made open by a lone last round.
func TestGetAndListBeforeTheLastRound(t *testing.T) {
	m := build(t, row4())
	answersOf(m.roundAt(302), cms, shows{"a", "500"}, shows{"b", "505"}, shows{"a", "510"})
	lacking("reader").in(m.roundAt(397))
	if got := m.judge(); agreesVerdicts(got) != only(0, N) {
		t.Errorf("%+v", got.Steps[0].Agrees)
	}
}

// Both rounds must count, after each kind of wait.
func TestBothRoundsCount(t *testing.T) {
	for _, w := range waits {
		for first, want := range map[int64]verdict{at(179): Y, at(180) - 1: Y, at(180): N, at(181): N} {
			m := build(t, w.row())
			for _, after := range []int64{first + at(5), first} {
				rd := m.placeRound(at(w.from) + after)
				rd.Node.Items = extra("stray", "w2")(slices.Clone(rd.Node.Items))
			}
			m.nothingBetween(at(w.from)+first, at(w.from)+first+at(5))
			m.getNothing("stray")
			if got := m.judge(); agreesVerdicts(got) != only(w.step, want) {
				t.Errorf("%s, first at %d: %+v", w.name, first, got.Steps[w.step].Agrees)
			}
		}
	}
}

// nothingBetween takes out the rounds whose node is read between two times, so that the two are
// in a row.
func (m *made) nothingBetween(from, to int64) {
	m.rounds = slices.DeleteFunc(m.rounds, func(rd record.Round) bool { return rd.Node.Start > from && rd.Node.Start < to })
}

// Without the node or a list there is nothing to compare.
func TestNoDifferenceToSee(t *testing.T) {
	m := build(t, row4())
	rd := m.roundAt(302)
	lacking("reader").in(rd)
	if len(differences(*rd)) != 1 {
		t.Fatalf("%+v", differences(*rd))
	}
	for name, fail := range map[string]func(*record.Round){
		"the node":        failNode,
		"the list before": func(rd *record.Round) { rd.Before.Pods.OK = false },
		"the list after":  func(rd *record.Round) { rd.After.Pods.OK = false },
	} {
		failed := *rd
		fail(&failed)
		if got := differences(failed); len(got) != 0 {
			t.Errorf("%s failed: %+v", name, got)
		}
	}
}

// While we have etcd stopped again the node counts no longer, and what it counted before stays. A
// round that does not count makes no pair with one that does.
func TestSecondRoundDoesNotCount(t *testing.T) {
	m := build(t, row7())
	m.outages[1] = record.Outage{What: record.WhatPutBackOld, Start: at(302.5), Ready: at(310)}
	m.getNothing("stray")
	for _, second := range []float64{297, 302} {
		m.editNode(second, extra("stray", "w1"))
	}
	r, err := readRunOf(m)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.nodeAndLists(0, map[int]bool{}); got.Verdict != Y {
		t.Errorf("%+v", got)
	}
}

// The step has one round that counts, its last one. The round before shows the same difference and
// is too early, so the last is alone.
func TestOneCountingRoundShowsADifference(t *testing.T) {
	m := build(t, row4())
	m.placeRound(at(820) + at(175))
	m.placeRound(at(820) + at(180))
	m.nothingBetween(at(995), at(1000))
	m.rounds = slices.DeleteFunc(m.rounds, func(rd record.Round) bool { return rd.Node.Start > at(1000) })
	m.getNothing("stray")
	for i := range m.rounds {
		if rd := &m.rounds[i]; rd.Node.Start >= at(995) {
			rd.Node.Items = extra("stray", "w1")(slices.Clone(rd.Node.Items))
		}
	}
	if got := m.judge().Steps[2].Agrees; got.Verdict != C {
		t.Errorf("%+v", got)
	}
}

// The reason told is that of the first pair of rounds.
func TestFirstPairIsTold(t *testing.T) {
	reader := lacking("reader")
	got := agreeing(t, map[float64]seen{302: reader, 307: reader, 352: reader, 357: reader})
	if reason := got.Steps[0].Agrees.Reason; !strings.Contains(reason, "at 307550000") {
		t.Error(reason)
	}
}
