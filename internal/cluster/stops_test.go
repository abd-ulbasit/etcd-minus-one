package cluster

import (
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A round is wholly inside a stop of ours or wholly outside it. One that lies partly in it has
// lists that failed or that come after the stop, and what it saw before it would not be judged.
func TestRoundPartlyInAStop(t *testing.T) {
	const part = "lies partly inside a stop or restart of ours at "
	cases := []struct {
		name       string
		start, end int64 // of the one round around that time
		refused    bool
	}{
		// The round at 397 ends as the API server's restart begins, at 400, or just after.
		{"ends as it begins", at(397), at(400), false},
		{"ends just after it began", at(397), at(400) + 1, true},
		{"reaches over all of it", at(397), at(460.4), true},
		// It was ready again at 460.
		{"begins as it ends", at(460), at(462.9), false},
		{"begins just before it ends", at(460) - 1, at(462.9), true},
	}
	for _, c := range cases {
		m := build(t, row1())
		m.without(402, 467)
		rd := record.Round{}
		if c.start < at(400) {
			rd = *m.roundAt(397)
			rd.End = c.end
		} else {
			later := build(t, row1())
			rd = *later.roundAt(462)
			shift(&rd, c.start)
			rd.End = c.end
		}
		i := slices.IndexFunc(m.rounds, func(x record.Round) bool { return x.Start >= c.start })
		if c.start < at(400) {
			m.rounds[i] = rd
		} else {
			m.rounds = slices.Insert(m.rounds, i, rd)
		}
		reasons := []string{"", "", ""}
		if c.refused {
			reasons = fromThenOn(0, part)
		}
		wantHoles(t, c.name, m, reasons...)
	}
}

// Each stop and restart of ours must show a new start of its program. Without one nothing was
// restarted, and the steps from there on show something else than they are meant to.
func TestStopWithoutNewStart(t *testing.T) {
	cases := []struct {
		program string
		of      func(p *record.Programs)
		step    int
	}{
		{"etcd", func(p *record.Programs) { p.Etcd = firstPrograms().Etcd }, 0},
		{"the apiserver", func(p *record.Programs) { p.APIServer = firstPrograms().APIServer }, 1},
		{"the kubelet", func(p *record.Programs) { p.Kubelet = firstPrograms().Kubelet }, 2},
	}
	for _, c := range cases {
		m := build(t, row7Twin())
		m.programsFrom(0, c.of)
		wantHoles(t, c.program, m, fromThenOn(c.step, c.program+" has no new start after we stopped it")...)
	}
	// The second outage alone: the first one's new start is not its own.
	m := build(t, row7Twin())
	first := *m.roundAt(37).Programs.Programs
	m.programsFrom(at(37), func(p *record.Programs) { p.Etcd = first.Etcd })
	wantHoles(t, "the second outage", m, fromThenOn(0, "etcd has no new start")...)
}

// A round that takes longer than 30 seconds, while we have nothing stopped, is a time without a
// round.
func TestLongRound(t *testing.T) {
	const long = "took more than 30 seconds"
	cases := []struct {
		name    string
		second  float64 // the round that is made long
		reasons []string
	}{
		{"within a step", 502, []string{"", long}},
		{"in the first step", 52, []string{long}},
		{"in the last step", 902, []string{"", "", long}},
		// It ends as the restart of the kubelet begins: still a round of step 2.
		{"up to a restart", 767, []string{"", long}},
	}
	for _, c := range cases {
		for extra, reasons := range [][]string{nil, c.reasons} {
			m := build(t, row1())
			m.without(c.second+5, c.second+35)
			m.roundAt(c.second).End = at(c.second+30) + int64(extra)
			wantHoles(t, c.name, m, reasons...)
		}
	}
	// The reviewer's run: one round for most of the first step.
	m := build(t, row1())
	late := *m.roundAt(392)
	m.without(57, 397)
	rd := m.roundAt(52)
	rd.After, rd.End, rd.Node, rd.Programs = late.After, late.End, late.Node, late.Programs
	wantHoles(t, "from 52 to 392", m, long)
	// While we have something stopped a round may take as long as the stop.
	m = build(t, row1())
	m.without(407, 447)
	m.roundAt(402).End = at(442)
	wantHoles(t, "during our restart", m)
}

// etcd and minus are names of their own: no reason says "the etcd".
func TestProgramNames(t *testing.T) {
	for name, want := range map[string]string{"etcd": "etcd", "minus": "minus", "apiserver": "the apiserver",
		"controller manager": "the controller manager"} {
		if got := called(name); got != want {
			t.Errorf("%s is called %q, want %q", name, got, want)
		}
	}
}

// The last round of step 1 shows a difference for the second time, and the
// restart of the API server begins in it. Its lists after come after the restart and agree with the
// node, so such a run was once told as right.
func TestDifferenceInARoundOverARestart(t *testing.T) {
	stopped := seen{node: func(items record.NodePods) record.NodePods {
		i := slices.IndexFunc(items, func(p record.NodePod) bool { return p.Name == "web-0" })
		items[i].Containers = record.Containers{{Name: "pause", State: record.StateExited}}
		return items
	}}
	run := func() *made {
		m := build(t, row1())
		for _, second := range []float64{392, 397} {
			rd := m.roundAt(second)
			rd.Node.Items = slices.Clone(rd.Node.Items)
			stopped.in(rd)
		}
		return m
	}
	if got := run().judge().Steps[0].Agrees; got.Verdict != N {
		t.Errorf("without the restart in it: %+v", got)
	}
	m := run()
	m.without(402, 467)
	later := *build(t, row1()).roundAt(462)
	shift(&later, at(459.4))
	rd := m.roundAt(397)
	rd.After, rd.End = later.After, later.End
	rd.After.Pods.Items = phase("web-0", "Failed")(rd.After.Pods.Items)
	wantHoles(t, "over the restart", m, fromThenOn(0, "lies partly inside a stop or restart")...)
}

// The step of a round could be taken from its start or from the reading of its node. The two differ
// only in a round that a restart begins in before the node is read, and such a run is refused.
func TestNoRoundBeginsAStepBeforeItsNode(t *testing.T) {
	m := build(t, row1())
	m.restarts[0].Start = at(397.5)
	if rd := m.roundAt(397); rd.Start >= m.restarts[0].Start || rd.Node.Start < m.restarts[0].Start {
		t.Fatal("the restart does not begin between the start of the round and its node")
	}
	wantHoles(t, "between", m, fromThenOn(0, "lies partly inside a stop or restart")...)
}

// The same holds for the restart of the kubelet and for a stop of etcd.
func TestRoundPartlyInAStopOfTheKubeletOrEtcd(t *testing.T) {
	const part = "lies partly inside a stop or restart of ours at "
	cases := []struct {
		name         string
		row          func() script
		second, stop float64 // the round before the stop, and when that begins
	}{
		{"the kubelet", row1, 797, 800},
		{"etcd", row7Twin, 7, 10},
	}
	for _, c := range cases {
		for extra, reasons := range [][]string{nil, fromThenOn(0, part)} {
			m := build(t, c.row())
			m.roundAt(c.second).End = at(c.stop) + int64(extra)
			wantHoles(t, c.name, m, reasons...)
		}
	}
}
