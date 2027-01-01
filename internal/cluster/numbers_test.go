package cluster

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// ready sets how many replicas the get of a round shows as ready.
func ready(m *made, second float64, n int64) {
	g := &m.roundAt(second).Gets[0]
	o := *g.Object
	rollout := *o.Rollout
	rollout.ReadyReplicas = n
	o.Rollout = &rollout
	g.Object = &o
}

// The numbers of the StatefulSet or Deployment are those at the end of each step.
func TestNumbers(t *testing.T) {
	for _, row := range []func() script{row1, row5} {
		m := build(t, row())
		for step, last := range []float64{397, 797, 1197} {
			ready(m, last-5, 7)
			ready(m, last, int64(step))
		}
		for step, s := range m.judge().Steps {
			if s.Numbers == nil || s.Numbers.ReadyReplicas != int64(step) || s.Numbers.Wanted != 1 {
				t.Errorf("step %d: %+v", step+1, s.Numbers)
			}
		}
	}
}

func TestNumbersThatAreNotThere(t *testing.T) {
	for _, row := range []func() script{row4, row7} {
		for step, s := range build(t, row()).judge().Steps {
			if s.Numbers != nil {
				t.Errorf("a ConfigMap has none: step %d: %+v", step+1, s.Numbers)
			}
		}
	}
	// Not there at the end: no numbers, whatever was there before.
	m := build(t, row1())
	editGet(&m.roundAt(1197).Gets[0], gone)
	if got := m.judge().Steps[2].Numbers; got != nil {
		t.Errorf("gone: %+v", got)
	}
	// The last get failed: the one before is the last that says something, also in a step that
	// cannot be judged.
	m = build(t, row1())
	ready(m, 1192, 7)
	g := &m.roundAt(1197).Gets[0]
	*g = record.Get{Resource: sets, Name: "web", Asked: record.Asked{Start: g.Start, End: g.End, Error: "refused"}}
	last := m.judge().Steps[2]
	if last.Confirmed.Verdict != C || last.Numbers == nil || last.Numbers.ReadyReplicas != 7 {
		t.Errorf("failed: %+v, %+v", last.Confirmed, last.Numbers)
	}
}
