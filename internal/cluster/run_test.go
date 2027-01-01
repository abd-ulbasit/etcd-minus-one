package cluster

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Each case breaks one thing that the whole run needs. reason "" means it is still all right.
func TestRunThatCannotBeJudged(t *testing.T) {
	addWrite := func(w Write) func(*made) {
		return func(m *made) { m.writes = append(m.writes, w) }
	}
	// A write that no rule could trip over, but for what the case says about it.
	other := Write{pods, "other", "7000", at(1090), at(1091), false}
	with := func(change func(*Write)) func(*made) {
		w := other
		change(&w)
		return addWrite(w)
	}
	restart := func(i int, change func(*record.Step)) func(*made) {
		return func(m *made) { change(&m.restarts[i]) }
	}
	outage := func(i int, change func(*record.Outage)) func(*made) {
		return func(m *made) { change(&m.outages[i]) }
	}
	cases := []struct {
		name   string
		row    func() script
		change func(*made)
		reason string
	}{
		{"nothing changed", row1, func(*made) {}, ""},
		{"no request", row1, func(m *made) { m.requests = nil }, "no request of ours"},
		{"a failed request", row1, func(m *made) { m.requests[1].OK, m.requests[1].Error = false, "conflict" },
			"failed: conflict"},
		{"a request that no log has", row1, func(m *made) { m.requests[1].Version = "5" }, "not in the list of writes"},
		{"a delete has no version", row1, func(m *made) {
			m.requests = append(m.requests, record.Request{Start: at(1), End: at(1.2), Who: "one", Op: record.OpDelete,
				Resource: cms, Name: "never", OK: true})
		}, ""},
		{"an unknown resource", row1, with(func(w *Write) { w.Resource = "pod" }), "unknown resource"},
		{"a config map", row1, with(func(w *Write) { w.Resource = cms }), ""},
		{"a deployment", row1, with(func(w *Write) { w.Resource = deps }), ""},
		{"no version", row1, with(func(w *Write) { w.Version = "" }), "no number"},
		{"a version below nothing", row1, with(func(w *Write) { w.Version = "-1" }), "no number"},
		{"a version with a letter", row1, with(func(w *Write) { w.Version = "1a" }), "no number"},
		{"confirmed as it was asked", row1, with(func(w *Write) { w.Confirmed = w.Asked }), ""},
		{"confirmed before it was asked", row1, with(func(w *Write) { w.Confirmed = w.Asked - 1 }), "times go back"},
		{"one restart", row1, func(m *made) { m.restarts = m.restarts[:1] }, "the restarts are"},
		{"the kubelet first", row1, func(m *made) {
			m.restarts[0].What, m.restarts[1].What = record.StepKubelet, record.StepAPIServer
		}, "the restarts are"},
		{"a restart as we began", row1, restart(0, func(s *record.Step) { s.Start = at(1) }), ""},
		{"a restart before we began", row1, restart(0, func(s *record.Step) { s.Start = at(1) - 1 }), "times go back"},
		{"ready as it started", row1, restart(1, func(s *record.Step) { s.Ready = s.Start }), ""},
		{"ready before it started", row1, restart(1, func(s *record.Step) { s.Ready = s.Start - 1 }), "times go back"},
		{"the kubelet as the API server is ready", row1, restart(1, func(s *record.Step) { s.Start = at(460) }), ""},
		{"the kubelet before", row1, restart(1, func(s *record.Step) { s.Start = at(460) - 1 }), "times go back"},
		{"an outage in a row without", row1, func(m *made) {
			m.outages = []record.Outage{{What: record.WhatCopy, Start: at(10), Ready: at(11)}}
			m.pairs = []record.Pair{{Outage: record.WhatCopy}}
		}, "does not stop etcd like this"},
		{"one outage of two", row7, func(m *made) { m.outages, m.pairs = m.outages[:1], m.pairs[:1] },
			"does not stop etcd like this"},
		{"an outage without its pair", row7, func(m *made) { m.pairs = m.pairs[:1] }, "not one each"},
		{"an outage ready as it started", row7, outage(0, func(o *record.Outage) { o.Ready = o.Start }), ""},
		{"an outage ready before", row7, outage(0, func(o *record.Outage) { o.Ready = o.Start - 1 }), "times go back"},
		{"an outage as the one before ends", row7, outage(1, func(o *record.Outage) { o.Start = at(15) }), ""},
		{"an outage inside the one before", row7, outage(1, func(o *record.Outage) { o.Start = at(15) - 1 }),
			"times go back"},
		{"an outage up to the restart", row7, outage(1, func(o *record.Outage) { o.Ready = at(400) }), ""},
		{"an outage into the restart", row7, outage(1, func(o *record.Outage) { o.Ready = at(400) + 1 }),
			"did not end before"},
		{"a round as the one before ends", row1, func(m *made) { m.roundAt(12).Start = at(7.9) }, ""},
		{"a round inside the one before", row1, func(m *made) { m.roundAt(12).Start = at(7.9) - 1 }, "times go back"},
		{"a round that ends before", row1, func(m *made) {
			rd := m.roundAt(1097)
			*rd = record.Round{Start: rd.Start, End: rd.Start - 1, Before: rd.Before, After: rd.After,
				Node: rd.Node, Programs: rd.Programs}
		}, "times go back"},
		{"a round with nothing in it that ends as it starts", row1, func(m *made) {
			m.rounds = append(m.rounds, record.Round{Start: at(1300), End: at(1300),
				Node: record.NodeReading{Asked: record.Asked{Start: at(1300), End: at(1300), OK: true}},
				Programs: record.ProgramReading{Asked: record.Asked{Start: at(1300), End: at(1300), OK: true},
					Programs: m.rounds[len(m.rounds)-1].Programs.Programs},
				Before: record.Lists{Objects: record.ObjectList{Resource: sets, Asked: record.Asked{Start: at(1300), End: at(1300)}},
					Pods: record.PodList{Asked: record.Asked{Start: at(1300), End: at(1300)}}},
				After: record.Lists{Objects: record.ObjectList{Asked: record.Asked{Start: at(1300), End: at(1300)}},
					Pods: record.PodList{Asked: record.Asked{Start: at(1300), End: at(1300)}}}})
		}, ""},
		{"another list", row1, func(m *made) { m.roundAt(12).Before.Objects.Resource = deps }, "lists deployments"},
		{"a get of another object", row1, func(m *made) { m.roundAt(12).Gets[0].Name = "other" }, "not the object"},
		{"a get of another kind", row1, func(m *made) { m.roundAt(12).Gets[0].Resource = deps }, "not the object"},
	}
	for _, c := range cases {
		m := build(t, c.row())
		c.change(m)
		want := []string{c.reason, c.reason, c.reason}
		if c.reason == "" {
			want = nil
		}
		// Rounds that were moved or changed may leave answers that no longer fit, so only a run that
		// is still to be judged is asked for its verdicts.
		if c.reason == "" {
			if _, err := readRunOf(m); err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		wantHoles(t, c.name, m, want...)
	}
}

// An answer asked before our first request belongs to no step.
func TestAnswerBeforeTheFirstRequest(t *testing.T) {
	m := build(t, row1())
	early := m.rounds[0]
	shift(&early, at(0.1))
	found := true
	early.Gets[0] = record.Get{Resource: sets, Name: "web", Asked: record.Asked{Start: at(0.2), End: at(0.3), OK: true},
		Found: &found}
	early.Gets[0].Object = &record.ClusterObject{Name: "web", Version: "1", Marks: []string{}}
	m.rounds = append([]record.Round{early}, m.rounds...)
	wantHoles(t, "an answer before", m)
}
