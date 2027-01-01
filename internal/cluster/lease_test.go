package cluster

import (
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The controller manager and the scheduler end themselves when they lose their lease, so from a
// stop of etcd or of the API server until 3 minutes after it they are named and not judged.
func TestLeaseAfterOurStop(t *testing.T) {
	const unasked = "nobody asked for"
	stops := []struct {
		name         string
		row          func() script
		start, ready float64
		step         int
	}{
		{"the first outage", row7, 10, 15, 0},
		{"the second outage", row7, 40, 50, 0},
		{"the restart of the API server", row1, 400, 460, 1},
	}
	for _, program := range []string{"controller manager", "scheduler"} {
		for _, s := range stops {
			for _, after := range []int64{at(s.start) - at(s.ready), 0, at(179), at(180), at(181)} {
				start := at(s.ready) + after
				m := build(t, s.row())
				m.programsFrom(start, restarted[program](start))
				reason, step := "", s.step
				if after == at(181) && s.name != "the first outage" {
					reason = unasked
				}
				// 181 seconds after the first outage is still within 3 minutes of the second.
				wantHoles(t, program+" after "+s.name, m, fromThenOn(step, reason)...)
				if reason == "" {
					wantNamed(t, m, step, Restart{program, "a new attempt", start})
				}
			}
		}
	}
}

func wantNamed(t *testing.T, m *made, step int, want Restart) {
	t.Helper()
	for i, s := range m.judge().Steps {
		var wanted []Restart
		if i == step {
			wanted = []Restart{want}
		}
		got := slices.DeleteFunc(slices.Clone(s.Restarts), func(r Restart) bool { return r.Program != want.Program })
		if !slices.Equal(got, wanted) {
			t.Errorf("step %d names %+v, want %+v", i+1, got, wanted)
		}
	}
}

// Before our first stop, after the window and after the kubelet's restart it is judged.
func TestLeaseOutsideOurStops(t *testing.T) {
	const unasked = "nobody asked for"
	for _, program := range []string{"controller manager", "scheduler"} {
		for start, step := range map[int64]int{at(302): 0, at(400) - 1: 0, at(640) + 1: 1, at(810): 2, at(1002): 2} {
			m := build(t, row1())
			m.programsFrom(start, restarted[program](start))
			wantHoles(t, program, m, fromThenOn(step, unasked)...)
		}
	}
}

// Stopped, it is judged by the time of the reading, and named once for as long as it is seen so.
func TestLeaseStopped(t *testing.T) {
	for _, program := range []string{"controller manager", "scheduler"} {
		state := stoppedAs[program][1]
		for second, reason := range map[float64]string{412: "", 637: "", 642: "did not run"} {
			m := build(t, row1())
			state(m.roundAt(second).Programs.Programs)
			wantHoles(t, program, m, fromThenOn(1, reason)...)
		}
		m := build(t, row1())
		for _, second := range []float64{412, 417, 427} {
			state(m.roundAt(second).Programs.Programs)
		}
		first := m.roundAt(412).Programs.Start
		second := m.roundAt(427).Programs.Start
		got := m.judge().Steps[1].Restarts
		want := []Restart{{program, "stopped", first}, {program, "stopped", second}}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", program, got, want)
		}
	}
}

// A restart that is excused is named also in a step that cannot be judged.
func TestLeaseNamedBesideAHole(t *testing.T) {
	m := build(t, row1())
	m.programsFrom(at(462), restarted["scheduler"](at(462)))
	failNode(m.roundAt(702))
	wantHoles(t, "a hole", m, "", "the reading of the node failed")
	wantNamed(t, m, 1, Restart{"scheduler", "a new attempt", at(462)})
}

// The first reading of all may fall into a stop of ours and find one of the two ended.
func TestLeaseStoppedInTheFirstReading(t *testing.T) {
	m := build(t, row7())
	for i := range m.rounds {
		if rd := &m.rounds[i]; rd.Start < at(12) {
			rd.Programs = record.ProgramReading{Asked: record.Asked{Start: rd.Programs.Start, End: rd.Programs.End,
				Error: "no answer"}}
		}
	}
	rd := m.roundAt(12)
	stoppedAs["scheduler"][1](rd.Programs.Programs)
	wantNamed(t, m, 0, Restart{"scheduler", "stopped", rd.Programs.Start})
}
