package cluster

import (
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// fromStep is a reason in one step and in none of the others.
func fromStep(step int, reason string) []string {
	reasons := []string{"", "", ""}
	reasons[step] = reason
	return reasons
}

func failNode(rd *record.Round) {
	rd.Node = record.NodeReading{Asked: record.Asked{Start: rd.Node.Start, End: rd.Node.End, Error: "no answer"}}
}

func TestNodeReadingFailed(t *testing.T) {
	const failed = "the reading of the node failed"
	for _, w := range waits {
		for after, reason := range map[int64]string{at(179): "", at(180) - 1: "", at(180): failed, at(181): failed} {
			m := build(t, w.row())
			failNode(m.placeRound(at(w.from) + after))
			wantHoles(t, w.name, m, fromStep(w.step, reason)...)
		}
	}
	// While we have a program stopped it does not count, however late that is.
	for _, second := range []float64{402, 457, 802} {
		m := build(t, row1())
		failNode(m.roundAt(second))
		wantHoles(t, "during our restart", m)
	}
}

// A failed reading of the programs is a hole where the round counts, as one of the node is. A
// later reading shows every restart by its attempt and start.
func TestProgramReadingFailed(t *testing.T) {
	const failed = "the reading of the programs failed"
	for _, w := range waits {
		for after, reason := range map[int64]string{at(179): "", at(180) - 1: "", at(180): failed, at(181): failed} {
			m := build(t, w.row())
			failPrograms(m.placeRound(at(w.from) + after))
			wantHoles(t, w.name, m, fromStep(w.step, reason)...)
		}
	}
	// While we have a program stopped no round counts, however late that is.
	for _, second := range []float64{402, 457, 802} {
		m := build(t, row1())
		failPrograms(m.roundAt(second))
		wantHoles(t, "during our restart", m)
	}
}

func failPrograms(rd *record.Round) {
	rd.Programs = record.ProgramReading{Asked: record.Asked{Start: rd.Programs.Start, End: rd.Programs.End,
		Error: "no answer"}}
}

func TestNodeBetweenTheLists(t *testing.T) {
	const between = "not read between the two lists"
	ends := map[string]func(*record.Round) int64{
		"the pods before":    func(rd *record.Round) int64 { return rd.Before.Pods.End },
		"the objects before": func(rd *record.Round) int64 { return rd.Before.Objects.End },
	}
	starts := map[string]func(*record.Round) *record.Asked{
		"the pods after":    func(rd *record.Round) *record.Asked { return &rd.After.Pods.Asked },
		"the objects after": func(rd *record.Round) *record.Asked { return &rd.After.Objects.Asked },
	}
	for step, second := range roundOfStep {
		for extra, reason := range []string{"", between} {
			for name, end := range ends {
				m := build(t, row1())
				rd := m.roundAt(second)
				// The other list before ends early.
				rd.Before.Pods.End, rd.Before.Objects.End = rd.Before.Pods.Start, rd.Before.Objects.Start
				other := &rd.Before.Pods
				if name == "the objects before" {
					rd.Before.Objects.End = at(second + 0.3)
				} else {
					other.End = at(second + 0.3)
				}
				rd.Node.Start = end(rd) - int64(extra)
				wantHoles(t, name, m, fromStep(step, reason)...)
			}
			for name, asked := range starts {
				m := build(t, row1())
				rd := m.roundAt(second)
				asked(rd).Start = rd.Node.End - int64(extra)
				wantHoles(t, name, m, fromStep(step, reason)...)
			}
		}
	}
	// A node that failed has times as well.
	m := build(t, row1())
	rd := m.roundAt(7)
	failNode(rd)
	rd.Node.Start = rd.Before.Pods.End - 1
	wantHoles(t, "a failed reading before the lists were in", m, between)
}

// The two readings are inside their round, as every get and list is.
func TestReadingTimes(t *testing.T) {
	parts := map[string]func(*record.Round) *record.Asked{
		"the node":     func(rd *record.Round) *record.Asked { return &rd.Node.Asked },
		"the programs": func(rd *record.Round) *record.Asked { return &rd.Programs.Asked },
	}
	for name, part := range parts {
		for _, change := range []func(*record.Round, *record.Asked){
			func(rd *record.Round, a *record.Asked) { a.Start = rd.Start - 1 },
			func(rd *record.Round, a *record.Asked) { a.End = a.Start - 1 },
			func(rd *record.Round, a *record.Asked) { a.End = rd.End + 1 },
		} {
			m := build(t, row1())
			rd := m.roundAt(72)
			change(rd, part(rd))
			if _, err := readRunOf(m); err == nil {
				t.Errorf("%s: %+v is taken", name, *part(rd))
			}
		}
	}
}

func TestStepWithoutCountingRound(t *testing.T) {
	const none = "no round that counts"
	// Step 1 ends before 3 minutes have passed since our last request, at 5.2.
	short := func(end int64) *made {
		m := build(t, row1())
		m.restarts[0] = record.Step{What: record.StepAPIServer, Start: end, Ready: at(460)}
		return m
	}
	r, err := readRunOf(short(at(182)))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.noCountingRound(0); got == "" {
		t.Error("no round of step 1 is late enough")
	}
	// The kubelet is restarted before the API server has been back for 3 minutes.
	m := build(t, row1())
	m.restarts[1] = record.Step{What: record.StepKubelet, Start: at(600), Ready: at(620)}
	r, err = readRunOf(m)
	if err != nil {
		t.Fatal(err)
	}
	if r.noCountingRound(0) != "" || r.noCountingRound(1) == "" || r.noCountingRound(2) != "" {
		t.Errorf("only step 2 is too short")
	}
	// Step 3 has one round that counts, or none.
	for after, reason := range map[int64]string{at(180): "", at(180) - 1: none} {
		m := build(t, row1())
		m.placeRound(at(820) + after)
		m.rounds = slices.DeleteFunc(m.rounds, func(rd record.Round) bool { return rd.Node.Start > at(820)+after })
		wantHoles(t, "the end of step 3", m, "", "", reason)
	}
}

func TestPodOfTheNodeWithoutGet(t *testing.T) {
	const missing = "which the node named in the round before"
	// A sandbox without a running container names a Pod as well.
	bare := func(items record.NodePods) record.NodePods {
		return append(items, record.NodePod{Sandbox: "s-old", Name: "old", UID: "u-old"})
	}
	for name, change := range map[string]onNode{"running": extra("old", "w1"), "not running": bare} {
		for step, second := range roundOfStep {
			m := build(t, row1())
			m.getNothing("old")
			m.editNode(second, change)
			next := m.roundAt(second + 5)
			next.Gets = slices.DeleteFunc(slices.Clone(next.Gets), func(g record.Get) bool { return g.Name == "old" })
			wantHoles(t, name, m, fromStep(step, missing)...)
		}
	}
	// The round that names it needs no get of it, and the one after the next none either.
	m := build(t, row1())
	m.editNode(302, bare)
	m.getNothing("old")
	for _, second := range []float64{302, 312} {
		rd := m.roundAt(second)
		rd.Gets = slices.DeleteFunc(slices.Clone(rd.Gets), func(g record.Get) bool { return g.Name == "old" })
	}
	wantHoles(t, "the round itself and a later one", m)
	// The round before can be of the step before.
	m = build(t, row1())
	m.editNode(397, bare)
	wantHoles(t, "across two steps", m, "", missing)
}

// A round whose node reading failed names no Pod, and the rounds after it are still looked at.
func TestPodOfTheNodeAfterAFailedReading(t *testing.T) {
	m := build(t, row1())
	failNode(m.roundAt(7))
	m.getNothing("old")
	m.editNode(302, extra("old", "w1"))
	rd := m.roundAt(307)
	rd.Gets = slices.DeleteFunc(slices.Clone(rd.Gets), func(g record.Get) bool { return g.Name == "old" })
	wantHoles(t, "later", m, "which the node named")
}

// In row 4 the ConfigMap is called ghost. Its get is no get of a Pod of that name.
func TestAGetOfAnObjectIsNoGetOfAPod(t *testing.T) {
	m := build(t, row4())
	m.editNode(302, extra("ghost", "w1"))
	wantHoles(t, "ghost", m, "which the node named")
}

// A restart that nobody asked for just before a stop of ours does not show after it: the new start
// is taken for ours, and etcd even counts its attempts from 0 again. So the last reading of the
// programs before each stop must be there.
func TestLastReadingBeforeAStop(t *testing.T) {
	const last = "the last reading of the programs before our stop"
	const failed = "the reading of the programs failed"
	// etcd restarts by itself at 30, and the two readings until our second outage, at 40, fail.
	m := build(t, row7Twin())
	failPrograms(m.roundAt(32))
	failPrograms(m.roundAt(37))
	wantHoles(t, "etcd", m, fromThenOn(0, last)...)
	// The controller manager restarts before the first outage, at 10, and again after it.
	m = build(t, row7Twin())
	m.programsFrom(at(20), restarted["controller manager"](at(20)))
	failPrograms(m.roundAt(7))
	wantHoles(t, "the controller manager", m, fromThenOn(0, last)...)
	// Before the restarts of the API server and of the kubelet. These rounds count as well.
	m = build(t, row1())
	failPrograms(m.roundAt(397))
	wantHoles(t, "the API server", m, failed, last, last)
	m = build(t, row1())
	failPrograms(m.roundAt(797))
	wantHoles(t, "the kubelet", m, "", failed, last)
	// A round that ends as the stop begins is before it.
	m = build(t, row7Twin())
	m.roundAt(37).End = at(40)
	failPrograms(m.roundAt(37))
	wantHoles(t, "ends as it begins", m, fromThenOn(0, last)...)
}

// An early failed reading with a good one between it and the next stop costs nothing.
func TestEarlierReadingBeforeAStop(t *testing.T) {
	for _, second := range []float64{2, 32} {
		m := build(t, row7Twin())
		failPrograms(m.roundAt(second))
		wantHoles(t, "not the last", m)
	}
}

// Without any reading before a stop there is no last one that succeeded.
func TestNoReadingBeforeAStop(t *testing.T) {
	m := build(t, row7Twin())
	m.without(0, 10)
	wantHoles(t, "none", m, fromThenOn(0, "there is no reading of the programs before our stop")...)
}
