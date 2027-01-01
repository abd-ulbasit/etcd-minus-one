package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func readRunOf(m *made) (*run, error) { return readRun(m.cluster(), m.writes, m.row) }

// wantHoles judges a run and wants each step that has a reason to be "cannot judge" with it.
func wantHoles(t *testing.T, name string, m *made, reasons ...string) {
	t.Helper()
	report := m.judge()
	for i, step := range report.Steps {
		want := ""
		if i < len(reasons) {
			want = reasons[i]
		}
		// A hole is a reason for every question of the step.
		for _, got := range []questions.Result{step.Confirmed, step.Runs, step.Agrees} {
			switch {
			case want == "" && got.Verdict != Y:
				t.Errorf("%s: step %d: %+v, want yes", name, i+1, got)
			case want != "" && (got.Verdict != C || !strings.Contains(got.Reason, want) || step.RightFrom != 0):
				t.Errorf("%s: step %d: %+v, want cannot judge: %s", name, i+1, step, want)
			}
		}
	}
}

func (m *made) roundAt(second float64) *record.Round {
	i := slices.IndexFunc(m.rounds, func(rd record.Round) bool { return rd.Start == at(second) })
	return &m.rounds[i]
}

// without takes out the rounds that begin from one moment up to, and not with, another.
func (m *made) without(from, to float64) {
	m.rounds = slices.DeleteFunc(m.rounds, func(rd record.Round) bool {
		return rd.Start >= at(from) && rd.Start < at(to)
	})
}

// moveRound makes the round that was to begin at second begin at another moment, with all that was
// asked in it.
func (m *made) moveRound(second float64, start int64) {
	shift(m.roundAt(second), start)
}

func shift(rd *record.Round, start int64) {
	by := start - rd.Start
	rd.Start, rd.End = start, rd.End+by
	rd.Gets = slices.Clone(rd.Gets)
	asked := []*record.Asked{&rd.Before.Pods.Asked, &rd.Before.Objects.Asked, &rd.After.Pods.Asked,
		&rd.After.Objects.Asked, &rd.Node.Asked, &rd.Programs.Asked}
	for i := range rd.Gets {
		asked = append(asked, &rd.Gets[i].Asked)
	}
	for _, a := range asked {
		a.Start, a.End = a.Start+by, a.End+by
	}
}

const noRound = "without a round"

func TestGaps(t *testing.T) {
	cases := []struct {
		name          string
		from, to, end float64 // the rounds taken out, and the next one
		start         float64 // when that one begins, for a gap of just 30 seconds
		reasons       []string
	}{
		// The round at 497 ends at 497.9.
		{"within a step", 502, 527, 527, 527.9, []string{"", noRound}},
		{"from the first request, at 1", 2, 27, 27, 31, []string{noRound}},
		// The round at 392 ends at 392.9, and the API server is away from 400 to 460.
		{"around our restart", 397, 482, 482, 482.9, []string{noRound, noRound}},
		// The round at 402 ends at 402.9, in the restart.
		{"from inside our restart", 407, 487, 487, 490, []string{"", noRound}},
		// The round at 772 ends at 772.9, and the kubelet is away from 800 to 820.
		{"around the kubelet's", 777, 822, 822, 822.9, []string{"", noRound, noRound}},
	}
	for _, c := range cases {
		for extra, reasons := range [][]string{nil, c.reasons} {
			m := build(t, row1())
			m.without(c.from, c.to)
			m.moveRound(c.end, at(c.start)+int64(extra))
			wantHoles(t, c.name, m, reasons...)
		}
	}
}

// A round before our first request is not where the time without one begins.
func TestRoundBeforeTheFirstRequest(t *testing.T) {
	m := build(t, row1())
	early := m.rounds[0]
	shift(&early, at(0.1))
	m.without(2, 27)
	m.moveRound(27, at(31))
	m.rounds = append([]record.Round{early}, m.rounds...)
	wantHoles(t, "an early round", m)
	// And the gaps after it are still seen.
	m.without(502, 537)
	wantHoles(t, "an early round and a gap", m, "", noRound)
	// One that begins with the first request counts.
	m = build(t, row1())
	m.without(7, 32)
	m.moveRound(2, at(1))
	m.moveRound(32, at(31.9))
	wantHoles(t, "a round at the first request", m)
}

// fail makes one get or list fail at these times, and widens the round so that it holds them.
func failIn(rd *record.Round, a *record.Asked, start, end int64) {
	rd.Start, rd.End = min(rd.Start, start), max(rd.End, end)
	*a = record.Asked{Start: start, End: end, Error: "refused"}
	// The node stays between the two lists.
	if a == &rd.Before.Pods.Asked || a == &rd.Before.Objects.Asked {
		rd.Node.Start, rd.Node.End = max(rd.Node.Start, end), max(rd.Node.End, end)
		for _, later := range []*record.Asked{&rd.After.Pods.Asked, &rd.After.Objects.Asked} {
			later.Start, later.End = max(later.Start, end), max(later.End, end)
		}
		rd.End = max(rd.End, rd.After.Objects.End)
	}
	if a == &rd.After.Pods.Asked || a == &rd.After.Objects.Asked {
		rd.Node.Start, rd.Node.End = min(rd.Node.Start, start), min(rd.Node.End, start)
	}
}

// fail makes the first get of the round that is on at start fail.
func fail(m *made, start, end int64) {
	i := slices.IndexFunc(m.rounds, func(rd record.Round) bool { return start < rd.Start+at(5) })
	failIn(&m.rounds[i], &m.rounds[i].Gets[0].Asked, start, end)
}

// The last request is answered at 5.2, so lists count from 35.2.
func TestFailedRequests(t *testing.T) {
	const failed = "a get or list failed"
	parts := map[string]func(*record.Round) *record.Asked{
		"the pods before":    func(rd *record.Round) *record.Asked { return &rd.Before.Pods.Asked },
		"the objects before": func(rd *record.Round) *record.Asked { return &rd.Before.Objects.Asked },
		"the pods after":     func(rd *record.Round) *record.Asked { return &rd.After.Pods.Asked },
		"the objects after":  func(rd *record.Round) *record.Asked { return &rd.After.Objects.Asked },
		"a get":              func(rd *record.Round) *record.Asked { return &rd.Gets[1].Asked },
	}
	cases := []struct {
		name       string
		start, end int64
		reasons    []string
		moved      float64 // a round that is moved to begin at start, so that none is partly in a stop
	}{
		{"29 seconds after", at(34.2), at(34.3), nil, 0},
		{"one microsecond early", at(35.2) - 1, at(35.3), nil, 0},
		{"after 30 seconds", at(35.2), at(35.3), []string{failed}, 0},
		{"31 seconds after", at(36.2), at(36.3), []string{failed}, 0},
		{"before we stopped anything", at(399), at(400) - 1, []string{failed}, 0},
		{"as the restart began", at(399), at(400), nil, 0},
		{"as it was ready again", at(459), at(460), nil, 0},
		{"after it was ready again", at(460), at(460) + 1, []string{"", failed}, 462},
		{"in step 3", at(830), at(831), []string{"", "", failed}, 0},
	}
	for part, asked := range parts {
		for _, c := range cases {
			m := build(t, row1())
			// The round that is on at that time, or the last one before.
			i := slices.IndexFunc(m.rounds, func(rd record.Round) bool { return c.start < rd.Start+at(5) })
			if c.moved > 0 {
				m.moveRound(c.moved, c.start)
				i = slices.IndexFunc(m.rounds, func(rd record.Round) bool { return rd.Start == c.start })
			}
			failIn(&m.rounds[i], asked(&m.rounds[i]), c.start, c.end)
			wantHoles(t, part+", "+c.name, m, c.reasons...)
		}
	}
}

func TestRequestedPodWithoutGet(t *testing.T) {
	const missing = "no get of the Pod reader"
	noGet := func(m *made, second float64, name string) {
		rd := m.roundAt(second)
		rd.Gets = slices.DeleteFunc(rd.Gets, func(g record.Get) bool { return g.Name == name })
	}
	for step, second := range roundOfStep {
		m := build(t, row4())
		noGet(m, second, "reader")
		reasons := []string{"", "", ""}
		reasons[step] = missing
		wantHoles(t, "reader", m, reasons...)
	}
	// A Pod that we ask for as the round begins is not asked for earlier.
	for extra, reasons := range [][]string{nil, {"no get of the Pod late"}} {
		m := build(t, row4())
		m.requests = append(m.requests, record.Request{Start: at(72) - int64(extra), End: at(72.2), Who: "one",
			Op: record.OpDelete, Resource: pods, Name: "late", OK: true})
		m.getNothing("late")
		noGet(m, 72, "late")
		wantHoles(t, "as the round began", m, reasons...)
	}
	// A request for a ConfigMap does not ask for a Pod of its name.
	m := build(t, row1())
	noGet(m, 72, "go")
	wantHoles(t, "not a Pod", m)
}

func TestStepWithoutAnswer(t *testing.T) {
	r, err := readRunOf(build(t, row4()))
	if err != nil {
		t.Fatal(err)
	}
	for step := range steps {
		if reason := r.notAnswered(step); reason != "" {
			t.Fatal(reason)
		}
	}
	// Each takes one of the things we want out of step 2, and nothing else.
	lose := map[string]func(*record.Round){
		"a list of pods ": func(rd *record.Round) { rd.Before.Pods.OK, rd.After.Pods.OK = false, false },
		"a list of configmaps ": func(rd *record.Round) {
			rd.Before.Objects.OK, rd.After.Objects.OK = false, false
		},
		"a get of configmaps ghost": func(rd *record.Round) { rd.Gets[0].OK = false },
		"a get of pods keep":        func(rd *record.Round) { rd.Gets[1].OK = false },
		"a get of pods reader":      func(rd *record.Round) { rd.Gets[2].OK = false },
	}
	for want, change := range lose {
		m := build(t, row4())
		for i := range m.rounds {
			if m.rounds[i].Start >= at(400) && m.rounds[i].Start < at(800) {
				change(&m.rounds[i])
			}
		}
		r, err := readRunOf(m)
		if err != nil {
			t.Fatal(err)
		}
		for step, wanted := range []string{"", "the step has no answer to " + want, ""} {
			if got := r.notAnswered(step); got != wanted {
				t.Errorf("step %d: %q, want %q", step+1, got, wanted)
			}
		}
	}
}

// A step so short that it has no round has no answer, and says so. The last one can be that.
func TestStepWithoutRound(t *testing.T) {
	m := build(t, row1())
	m.without(802, 1200)
	wantHoles(t, "no round after the kubelet's restart", m, "", "", "no answer")
}

func TestLongRestarts(t *testing.T) {
	const long = "more than 3 minutes"
	for step, second := range []float64{400, 800} {
		for _, extra := range []int64{-1_000_000, 0, 1, 1_000_000} {
			m := build(t, row1())
			m.restarts[step].Ready = at(second+180) + extra
			if step == 0 {
				m.restarts[1] = record.Step{What: record.StepKubelet, Start: at(800), Ready: at(820)}
			}
			reasons := []string{"", "", ""}
			if extra > 0 {
				reasons[step+1] = long
			}
			wantHoles(t, long, m, reasons...)
		}
	}
	for extra, reasons := range [][]string{nil, {long}} {
		s := row7Twin()
		s.outages[0].Ready = at(10+180) + int64(extra)
		s.outages[1] = record.Outage{What: record.WhatPutBackNow, Start: at(200), Ready: at(210)}
		m := build(t, s)
		// The rounds of the model fail during the restart and outages that it knows. These are of a
		// run with no outage.
		m.rounds = build(t, script{number: 7, changes: s.changes}).rounds
		// So they show no new start of etcd either.
		for _, second := range []float64{12, 202} {
			m.programsFrom(at(second), restarted["etcd"](at(second-1)))
		}
		wantHoles(t, "a long outage", m, reasons...)
	}
}
