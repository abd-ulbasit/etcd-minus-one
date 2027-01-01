package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestRightFrom(t *testing.T) {
	lose := func(m *made, second float64) {
		editGet(&m.roundAt(second).Gets[0], gone)
	}
	cases := []struct {
		name  string
		wrong []float64
		want  int64
	}{
		{"none wrong", nil, at(462)},
		{"two rounds", []float64{472, 502}, at(507)},
		{"the last round but one", []float64{792}, at(797)},
		{"the last round", []float64{797}, 0},
	}
	for _, c := range cases {
		m := build(t, row1())
		for _, second := range c.wrong {
			lose(m, second)
		}
		got := m.judge().Steps[1]
		if got.RightFrom != c.want {
			t.Errorf("%s: right from %d, want %d", c.name, got.RightFrom, c.want)
		}
	}
	// An answer that cannot be judged is not right either.
	m := build(t, row1())
	m.tamper(t, 1, oneGet, sets, "web", showAs("web", 5, "w1", "w2"))
	if got := m.judge().Steps[1]; got.RightFrom != at(707) || got.Confirmed.Verdict != C {
		t.Errorf("after one that cannot be judged: %+v", got)
	}
}

// A "no" that was seen stays one, whatever else could not be judged, and the first reason of the
// worst answer is told.
func TestWorse(t *testing.T) {
	results := []questions.Result{yes(), cannot("first cannot"), cannot("second cannot"), no("first no"), no("second no")}
	order := func(picked ...int) string {
		result := yes()
		for _, i := range picked {
			result = worse(result, results[i])
		}
		return result.Reason
	}
	cases := map[string][]int{
		"":             {0, 0},
		"first cannot": {0, 1, 0, 2},
		"first no":     {1, 3, 4, 2, 0},
		"second no":    {4, 3},
	}
	for want, picked := range cases {
		if got := order(picked...); got != want {
			t.Errorf("%v: %q, want %q", picked, got, want)
		}
	}
}

// The reason says which get or list it was, so that it can be found in the file.
func TestReason(t *testing.T) {
	m := build(t, row1())
	m.tamper(t, 0, oneGet, sets, "web", gone)
	reason := m.judge().Steps[0].Confirmed.Reason
	for _, part := range []string{"get", sets, "302200000", "web"} {
		if !strings.Contains(reason, part) {
			t.Errorf("%q lacks %q", reason, part)
		}
	}
	report := m.judge()
	if slices.ContainsFunc(report.Steps[1:], func(s StepReport) bool { return s.Confirmed.Reason != "" }) {
		t.Error("a reason with a yes")
	}
}

// onNodeBefore makes the node run a Pod too many in every round read before a time.
func (m *made) onNodeBefore(t int64) {
	m.getNothing("stray")
	for i := range m.rounds {
		if rd := &m.rounds[i]; rd.Node.Start < t {
			rd.Node.Items = extra("stray", "w2")(slices.Clone(rd.Node.Items))
		}
	}
}

// The node is right from 179 or 181 seconds after the last request or restart: yes or no, and
// both with that time.
func TestRightFromTheNode(t *testing.T) {
	for _, w := range waits {
		for after, want := range map[int64]verdict{at(179): Y, at(181): N} {
			m := build(t, w.row())
			if after > at(180) {
				m.placeRound(at(w.from) + at(180))
			}
			from := m.placeRound(at(w.from) + after).Start
			m.onNodeBefore(at(w.from) + after)
			got := m.judge()
			if runsVerdicts(got)[w.step] != want || got.Steps[w.step].RightFrom != from {
				t.Errorf("%s, right from %d: %+v, want %v from %d", w.name, after, got.Steps[w.step], want, from)
			}
		}
	}
}

func TestRightFromOverAllQuestions(t *testing.T) {
	// Shown as not running while it runs: only question 6 sees that.
	reader := bothLists(phase("reader", record.PhasePending), nil)
	listed := func(rd *record.Round) { differing(rd, cms) }
	cases := []struct {
		name   string
		change func(*made)
		step   int
		want   float64
	}{
		// The lists count from 35.2: this one is looked at all the same.
		{"get and list before they count", func(m *made) { listed(m.roundAt(12)) }, 0, 17},
		{"get and list", func(m *made) { listed(m.roundAt(302)) }, 0, 307},
		{"one round of the node and the lists", func(m *made) { reader.in(m.roundAt(302)) }, 0, 7},
		{"two of them", func(m *made) { reader.in(m.roundAt(302)); reader.in(m.roundAt(307)) }, 0, 312},
		{"two before the node counts", func(m *made) { reader.in(m.roundAt(22)); reader.in(m.roundAt(27)) }, 0, 32},
		{"two in two steps", func(m *made) { reader.in(m.roundAt(397)); reader.in(m.roundAt(402)) }, 1, 462},
		{"the last round alone", func(m *made) { reader.in(m.roundAt(797)) }, 1, 462},
		{"the last two", func(m *made) { reader.in(m.roundAt(792)); reader.in(m.roundAt(797)) }, 1, 0},
		{"the node before it counts", func(m *made) { extraOn(m, 22) }, 0, 27},
		// A round in which no get or list was answered still shows what the node runs.
		{"the node during our restart", func(m *made) { extraOn(m, 457) }, 1, 462},
		{"lists during our restart", func(m *made) { reader.in(m.roundAt(452)); reader.in(m.roundAt(457)) }, 1, 462},
	}
	for _, c := range cases {
		m := build(t, row4())
		m.getNothing("stray")
		c.change(m)
		if got := m.judge().Steps[c.step].RightFrom; got != at(c.want) {
			t.Errorf("%s: right from %d, want %v", c.name, got, c.want)
		}
	}
}

func extraOn(m *made, second float64) {
	m.editNode(second, extra("stray", "w1"))
}

// A node that is wrong in a round with no answers of its own counts against what came before it.
func TestRightFromAfterARoundWithoutAnswers(t *testing.T) {
	m := build(t, row4())
	m.getNothing("stray")
	rd := m.roundAt(302)
	rd.Before.Pods.OK, rd.Before.Objects.OK, rd.After.Pods.OK, rd.After.Objects.OK = false, false, false, false
	for i := range rd.Gets {
		rd.Gets = slices.Clone(rd.Gets)
		rd.Gets[i].OK = false
	}
	extraOn(m, 302)
	r, err := readRunOf(m)
	if err != nil {
		t.Fatal(err)
	}
	_, wrong := r.nodeRuns(0)
	if got := r.rightFrom(0, wrong); got != at(307) {
		t.Errorf("right from %d", got)
	}
}

// The first two rounds of all are a pair like any other.
func TestRightFromAfterTheFirstPair(t *testing.T) {
	m := build(t, row4())
	pending := bothLists(phase("keep", record.PhasePending), nil)
	pending.in(m.roundAt(2))
	pending.in(m.roundAt(7))
	if got := m.judge().Steps[0].RightFrom; got != at(12) {
		t.Errorf("right from %d", got)
	}
}

// The last round of a step and the first of the next are no pair.
func TestNoPairOverTwoSteps(t *testing.T) {
	m := build(t, row4())
	pending := bothLists(phase("reader", record.PhasePending), nil)
	pending.in(m.roundAt(797))
	pending.in(m.roundAt(802))
	if got := m.judge().Steps[2].RightFrom; got != at(802) {
		t.Errorf("right from %d", got)
	}
}

// An answer that only question 1 cannot judge is not right either: get and lists agree on it.
func TestRightFromAfterWhatNoWriteHas(t *testing.T) {
	m := build(t, row1())
	for _, where := range []place{beforeList, oneGet, afterList} {
		m.tamper(t, 1, where, sets, "web", showAs("web", 5, "w1", "w2"))
	}
	got := m.judge().Steps[1]
	if got.Confirmed.Verdict != C || got.Agrees.Verdict != Y || got.RightFrom != at(707) {
		t.Errorf("%+v", got)
	}
}

// A reading of the node that failed before it counts says nothing wrong about the node.
func TestRightFromWithAFailedReading(t *testing.T) {
	m := build(t, row4())
	failNode(m.roundAt(22))
	if got := m.judge().Steps[0].RightFrom; got != at(7) {
		t.Errorf("right from %d", got)
	}
}

// A round that is too early to count is still looked at for every Pod, not only for the first.
func TestRightFromAfterALaterPodOfAnEarlyRound(t *testing.T) {
	m := build(t, row4())
	reader := bothLists(phase("reader", record.PhasePending), nil)
	reader.in(m.roundAt(22))
	reader.in(m.roundAt(27))
	// keep differs in the second round alone, and is looked at before reader.
	bothLists(phase("keep", record.PhasePending), nil).in(m.roundAt(27))
	if got := m.judge().Steps[0].RightFrom; got != at(32) {
		t.Errorf("right from %d", got)
	}
}
