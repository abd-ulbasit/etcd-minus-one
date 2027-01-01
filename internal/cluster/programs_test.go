package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// change is given what a program is, and changes it.
type programEdit func(*record.Programs)

// programsFrom changes every reading of the programs that begins at from or later.
func (m *made) programsFrom(from int64, change programEdit) {
	for i := range m.rounds {
		if p := m.rounds[i].Programs; p.OK && p.Start >= from {
			cloned := *p.Programs
			change(&cloned)
			m.rounds[i].Programs.Programs = &cloned
		}
	}
}

// restarted is each program started anew at a moment. A static pod has a new attempt too.
var restarted = map[string]func(start int64) programEdit{
	"etcd": func(start int64) programEdit {
		return func(p *record.Programs) { p.Etcd.Start, p.Etcd.Attempt = start, p.Etcd.Attempt+1 }
	},
	"apiserver": func(start int64) programEdit {
		return func(p *record.Programs) { p.APIServer.Start, p.APIServer.Attempt = start, p.APIServer.Attempt+1 }
	},
	"controller manager": func(start int64) programEdit {
		return func(p *record.Programs) {
			p.ControllerManager.Start, p.ControllerManager.Attempt = start, p.ControllerManager.Attempt+1
		}
	},
	"scheduler": func(start int64) programEdit {
		return func(p *record.Programs) { p.Scheduler.Start, p.Scheduler.Attempt = start, p.Scheduler.Attempt+1 }
	},
	"kubelet": func(start int64) programEdit {
		return func(p *record.Programs) { p.Kubelet.Start = start }
	},
	"minus": func(start int64) programEdit {
		return func(p *record.Programs) { p.Minus.Start = start }
	},
}

// stoppedAs is each program in a state in which it does not run.
var stoppedAs = map[string][]programEdit{
	"etcd":               staticStates(func(p *record.Programs) *record.StaticPod { return &p.Etcd }),
	"apiserver":          staticStates(func(p *record.Programs) *record.StaticPod { return &p.APIServer }),
	"controller manager": staticStates(func(p *record.Programs) *record.StaticPod { return &p.ControllerManager }),
	"scheduler":          staticStates(func(p *record.Programs) *record.StaticPod { return &p.Scheduler }),
	"kubelet":            serviceStates(func(p *record.Programs) *record.Service { return &p.Kubelet }),
	"minus":              serviceStates(func(p *record.Programs) *record.Service { return &p.Minus }),
}

func staticStates(of func(*record.Programs) *record.StaticPod) []programEdit {
	var all []programEdit
	for _, state := range []string{record.StateCreated, record.StateExited, record.StateUnknown} {
		all = append(all, func(p *record.Programs) { of(p).State = state })
	}
	return all
}

func serviceStates(of func(*record.Programs) *record.Service) []programEdit {
	var all []programEdit
	for _, state := range []string{"inactive", "failed", "activating", "deactivating", "reloading"} {
		all = append(all, func(p *record.Programs) { of(p).State = state })
	}
	return all
}

// fromThenOn is a reason in a step and in every step after it.
func fromThenOn(step int, reason string) []string {
	reasons := []string{"", "", ""}
	for i := step; i < steps; i++ {
		reasons[i] = reason
	}
	return reasons
}

// A restart that nobody asked for, in each step. The node itself is not in the file: its restart
// shows as one of every program.
func TestRestartNobodyAskedFor(t *testing.T) {
	const unasked = "nobody asked for"
	for step, second := range roundOfStep {
		for name, anew := range restarted {
			m := build(t, row1())
			m.programsFrom(at(second), anew(at(second)))
			wantHoles(t, name, m, fromThenOn(step, name+" has a new attempt")...)
		}
		m := build(t, row1())
		for _, anew := range restarted {
			m.programsFrom(at(second), anew(at(second)))
		}
		wantHoles(t, "the node", m, fromThenOn(step, unasked)...)
	}
}

// A program that is seen stopped, in one round alone or in the last one of all.
func TestStoppedProgram(t *testing.T) {
	for step, second := range []float64{302, 702, 1097} {
		for name, states := range stoppedAs {
			for _, state := range states {
				m := build(t, row1())
				state(m.roundAt(second).Programs.Programs)
				wantHoles(t, name, m, fromThenOn(step, name+" did not run")...)
			}
		}
	}
}

// Each stop of ours excuses its own program, from its start until it was ready again.
func TestOurOwnRestarts(t *testing.T) {
	const unasked = "nobody asked for"
	// The two restarts and an outage of row 7, by the program that each one stops.
	ours := []struct {
		program      string
		row          func() script
		start, ready float64
		step         int
	}{
		{"apiserver", row1, 400, 460, 1},
		{"kubelet", row1, 800, 820, 2},
		{"etcd", row7, 40, 50, 0},
	}
	for _, o := range ours {
		moments := map[int64]string{at(o.start) - 1: unasked, at(o.start): "", at(o.ready): "", at(o.ready) + 1: unasked}
		for start, reason := range moments {
			for name, anew := range restarted {
				want := reason
				if name == "controller manager" || name == "scheduler" {
					continue
				}
				if name != o.program {
					want = unasked
				}
				m := build(t, o.row())
				// Only the start that is tried here is there for the stop of this program.
				if name == o.program {
					withoutNewStart(m, o.program, at(o.start))
				}
				m.programsFrom(at(o.ready)+at(1), anew(start))
				step := o.step
				if start < at(o.start) && step > 0 {
					step--
				}
				reasons := fromThenOn(step, want)
				wantHoles(t, name+" in the stop of "+o.program, m, reasons...)
			}
		}
	}
}

// withoutNewStart leaves a program, from a moment on, as it was read before that.
func withoutNewStart(m *made, name string, from int64) {
	var before record.Programs
	for _, rd := range m.rounds {
		if rd.Start < from {
			before = *rd.Programs.Programs
		}
	}
	m.programsFrom(from, func(p *record.Programs) {
		switch name {
		case "etcd":
			p.Etcd = before.Etcd
		case "apiserver":
			p.APIServer = before.APIServer
		case "kubelet":
			p.Kubelet = before.Kubelet
		}
	})
}

// A stopped program is excused while we have it stopped: a reading that reaches into that time.
func TestStoppedInOurStop(t *testing.T) {
	state := map[string]programEdit{"apiserver": stoppedAs["apiserver"][1], "kubelet": stoppedAs["kubelet"][0]}
	for name, o := range map[string]struct{ start, ready float64 }{"apiserver": {400, 460}, "kubelet": {800, 820}} {
		cases := []struct {
			start, end int64
			stopped    bool
		}{
			{at(o.start) - 2, at(o.start) - 1, true},
			{at(o.start) - 1, at(o.start), false},
			{at(o.ready), at(o.ready) + 1, false},
			{at(o.ready) + 1, at(o.ready) + 2, true},
		}
		for _, c := range cases {
			m := build(t, row1())
			r, err := readRunOf(m)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(r.rounds, func(rd record.Round) bool { return rd.Start > at(o.ready+30) })
			p := r.rounds[i].Programs
			p.Start, p.End = c.start, c.end
			cloned := *p.Programs
			state[name](&cloned)
			p.Programs = &cloned
			r.rounds, r.troubles = []record.Round{{Programs: p}}, nil
			r.followPrograms()
			stopped := slices.ContainsFunc(r.troubles, func(x trouble) bool {
				return strings.Contains(x.reason, "did not run")
			})
			if stopped != c.stopped {
				t.Errorf("%s read from %d to %d: %+v", name, c.start, c.end, r.troubles)
			}
		}
	}
}

// One stop of ours starts a program anew once.
func TestSecondStartInOneStop(t *testing.T) {
	const unasked = "nobody asked for"
	m := build(t, row1())
	m.programsFrom(at(447), restarted["apiserver"](at(440)))
	wantHoles(t, "twice", m, fromThenOn(1, unasked)...)
	// An attempt that rises by two says that one was not seen.
	m = build(t, row1())
	m.programsFrom(at(431), func(p *record.Programs) { p.APIServer.Attempt = 2 })
	wantHoles(t, "by two", m, fromThenOn(1, unasked)...)
	// A new attempt with the old start is no start of ours.
	m = build(t, row1())
	m.programsFrom(at(702), func(p *record.Programs) { p.APIServer.Attempt = 2 })
	wantHoles(t, "the attempt alone", m, fromThenOn(1, unasked)...)
	// An etcd that was taken away and put back counts from 0 again.
	m = build(t, row7())
	m.programsFrom(0, func(p *record.Programs) {
		if p.Etcd.Start < at(10) {
			p.Etcd.Attempt = 3
		}
	})
	wantHoles(t, "fewer attempts", m)
}

// The first reading is what the others are held against. It says by itself when a program was
// started after our first request.
func TestFirstReading(t *testing.T) {
	const unasked = "nobody asked for"
	for start, reason := range map[int64]string{at(1): "", at(1) + 1: unasked} {
		m := build(t, row1())
		m.programsFrom(0, restarted["minus"](start))
		wantHoles(t, "the first reading", m, fromThenOn(0, reason)...)
	}
	// Attempts of before we began are none of ours.
	m := build(t, row1())
	m.programsFrom(0, func(p *record.Programs) { p.Scheduler.Attempt = 4 })
	wantHoles(t, "old attempts", m)
}

// A restart behind a failed early reading is still found in a later one.
func TestRestartAfterAFailedReading(t *testing.T) {
	m := build(t, row1())
	failPrograms(m.roundAt(7))
	m.programsFrom(at(7), restarted["minus"](at(7)))
	wantHoles(t, "behind it", m, fromThenOn(0, "minus has a new attempt")...)
	m = build(t, row1())
	failPrograms(m.roundAt(7))
	m.programsFrom(at(702), restarted["minus"](at(702)))
	wantHoles(t, "later", m, "", "minus has a new attempt", "minus has")
}

// Stopped from within our restart until after it: the later readings are not excused by the first.
func TestStillStoppedAfterOurStop(t *testing.T) {
	m := build(t, row1())
	for _, second := range []float64{457, 462} {
		stoppedAs["apiserver"][1](m.roundAt(second).Programs.Programs)
	}
	wantHoles(t, "still", m, fromThenOn(1, "the apiserver did not run")...)
}
