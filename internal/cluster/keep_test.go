package cluster

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// keep is never touched: anything else is a run that cannot be judged, not a "no".
func TestKeep(t *testing.T) {
	again := func(p *record.NodePod) { p.Containers[0].Attempt = 1 }
	ended := func(p *record.NodePod) {
		p.Containers = append(p.Containers, record.Container{Name: "pause", Attempt: 1, State: record.StateExited})
	}
	cases := map[string]struct {
		change onNode
		reason string
	}{
		"missing":          {withoutPod("keep"), "keep stopped"},
		"stopped":          {exited("keep"), "keep stopped"},
		"a new attempt":    {editPod("keep", again), "keep has a new attempt"},
		"an ended new one": {editPod("keep", ended), "keep has a new attempt"},
		"in a new sandbox": {editPod("keep", func(p *record.NodePod) { p.Sandbox = "s-new" }), "keep stopped"},
		"an ended new one listed first": {editPod("keep", func(p *record.NodePod) {
			p.Containers = append(record.Containers{{Name: "pause", Attempt: 1, State: record.StateExited}}, p.Containers...)
		}), "keep has a new attempt"},
		"under another UID": {editPod("keep", func(p *record.NodePod) { p.UID = "other" }), ""},
	}
	for name, c := range cases {
		for step, second := range []float64{12, 402, 1097} {
			m := build(t, row1())
			m.editNode(second, c.change)
			wantHoles(t, name, m, fromThenOn(step, c.reason)...)
		}
	}
}

// keep is our first request, so the node does not run it at once. It has to by the time the node
// counts.
func TestKeepNotYetRunning(t *testing.T) {
	const never = "keep did not run"
	without := func(until int64) *made {
		m := build(t, row1())
		for i := range m.rounds {
			if m.rounds[i].Node.Start < until {
				m.rounds[i].Node.Items = withoutPod("keep")(append(record.NodePods{}, m.rounds[i].Node.Items...))
			}
		}
		return m
	}
	wantHoles(t, "early", without(at(180)))
	wantHoles(t, "until it counts", without(at(192)), never, never, never)
	wantHoles(t, "for ever", without(at(2000)), never, never, never)
}

// A reading that failed says nothing about keep, and the ones after it are still read.
func TestKeepAfterAFailedReading(t *testing.T) {
	m := build(t, row1())
	failNode(m.roundAt(7))
	m.editNode(702, exited("keep"))
	wantHoles(t, "later", m, fromThenOn(1, "keep stopped")...)
}

// An attempt that ended before keep ever ran is a new attempt all the same.
func TestKeepAttemptBeforeItRan(t *testing.T) {
	m := build(t, row1())
	m.editNode(2, editPod("keep", func(p *record.NodePod) {
		p.Containers[0] = record.Container{Name: "pause", Attempt: 1, State: record.StateExited}
	}))
	wantHoles(t, "before it ran", m, fromThenOn(0, "keep has a new attempt")...)
}

// A second Pod of the name beside the first is question 5's business: keep itself has not stopped.
func TestKeepBesideAnother(t *testing.T) {
	m := build(t, row1())
	m.editNode(302, func(items record.NodePods) record.NodePods {
		other := nodePod("keep", "u-keep", "w1")
		other.Sandbox = "s-other"
		return append(record.NodePods{other}, items...)
	})
	got := m.judge()
	if runsVerdicts(got) != only(0, N) || verdicts(got) != only(0, Y) {
		t.Errorf("%+v", got.Steps)
	}
}
