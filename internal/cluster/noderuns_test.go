package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// onNode changes what the node is read to run in one round.
type onNode func(record.NodePods) record.NodePods

func (m *made) editNode(second float64, change onNode) {
	rd := m.roundAt(second)
	rd.Node.Items = change(slices.Clone(rd.Node.Items))
}

// editPod changes one Pod of the node. The containers are its own copy.
func editPod(name string, change func(*record.NodePod)) onNode {
	return func(items record.NodePods) record.NodePods {
		i := slices.IndexFunc(items, func(p record.NodePod) bool { return p.Name == name })
		items[i].Containers = slices.Clone(items[i].Containers)
		change(&items[i])
		return items
	}
}

func withMark(name, mark string) onNode {
	return editPod(name, func(p *record.NodePod) { p.Mark = mark })
}

func withoutPod(name string) onNode {
	return func(items record.NodePods) record.NodePods {
		return slices.DeleteFunc(items, func(p record.NodePod) bool { return p.Name == name })
	}
}

func exited(name string) onNode {
	return editPod(name, func(p *record.NodePod) { p.Containers[0].State = record.StateExited })
}

// extra adds a Pod that runs. The round has to get it, or the round after it has a hole.
func extra(name, mark string) onNode {
	return func(items record.NodePods) record.NodePods {
		p := nodePod(name, "u-"+name, mark)
		p.Sandbox = "s2-" + name
		return append(items, p)
	}
}

// getNothing adds a get that finds no Pod of this name to every round.
func (m *made) getNothing(name string) {
	for i := range m.rounds {
		rd := &m.rounds[i]
		has := func(g record.Get) bool { return g.Resource == pods && g.Name == name }
		if slices.ContainsFunc(rd.Gets, has) {
			continue
		}
		found := false
		get := record.Get{Resource: pods, Name: name, Asked: rd.Gets[0].Asked, Found: &found}
		rd.Gets = append(slices.Clone(rd.Gets), get)
	}
}

// wrongNodes are the ways in which a node is wrong for a row, each by its name.
func wrongNodes(m *made) map[string]onNode {
	all := map[string]onNode{
		"one too many":             extra("stray", "w2"),
		"two with the same name":   extra("keep", "w1"),
		"one more without a mark":  extra("stray", ""),
		"a second container":       editPod("keep", addContainer),
		"keep with the wrong mark": withMark("keep", "w2"),
	}
	// The made up run's node holds what the row asks for, and in row 5 two Pods with made up names.
	for _, p := range m.rounds[len(m.rounds)-1].Node.Items {
		if p.Name == "keep" {
			continue
		}
		all[p.Name+" with the wrong mark"] = withMark(p.Name, "w3")
		all[p.Name+" missing"] = withoutPod(p.Name)
		all[p.Name+" not running"] = exited(p.Name)
		all[p.Name+" twice"] = extra(p.Name, p.Mark)
	}
	return all
}

func addContainer(p *record.NodePod) {
	p.Containers = append(p.Containers, record.Container{Name: "more", State: record.StateRunning})
}

func TestNodeRunsWhatWasNotAsked(t *testing.T) {
	for row, s := range all() {
		for name, wrong := range wrongNodes(build(t, s())) {
			for step, second := range roundOfStep {
				m := build(t, s())
				m.getNothing("stray")
				m.editNode(second, wrong)
				report := m.judge()
				if runsVerdicts(report) != only(step, N) || verdicts(report) != only(0, Y) {
					t.Errorf("%s, %s in step %d: %+v", row, name, step+1, report.Steps)
				}
			}
		}
	}
}

// In row 5 Kubernetes makes the names up: any will do, but each Pod has its own.
func TestNodeRunsMadeUpNames(t *testing.T) {
	rename := func(from, to string) onNode {
		return editPod(from, func(p *record.NodePod) { p.Name = to })
	}
	m := build(t, row5())
	m.getNothing("web-x")
	m.editNode(702, rename("web-b", "web-x"))
	if got := m.judge(); runsVerdicts(got) != only(0, Y) {
		t.Errorf("another name: %+v", got.Steps)
	}
	for name, change := range map[string]onNode{
		"both of one name": rename("web-b", "web-c"),
		"the name of keep": rename("web-b", "keep"),
	} {
		m := build(t, row5())
		m.editNode(702, change)
		if got := m.judge(); runsVerdicts(got) != only(1, N) {
			t.Errorf("%s: %+v", name, got.Steps)
		}
	}
}

func TestRunsReason(t *testing.T) {
	m := build(t, row1())
	m.editNode(702, withMark("web-0", "w1"))
	reason := m.judge().Steps[1].Runs.Reason
	for _, part := range []string{"702550000", "keep w1, web-0 w1", "keep w1, web-0 w2"} {
		if !strings.Contains(reason, part) {
			t.Errorf("%q lacks %q", reason, part)
		}
	}
}

// placeRound moves a round so that its node is read at t, and takes out those it would overlap.
func (m *made) placeRound(t int64) *record.Round {
	i := slices.IndexFunc(m.rounds, func(rd record.Round) bool { return rd.Node.Start > t })
	if i < 0 {
		i = len(m.rounds)
	}
	// The round that is copied has to be one that was answered.
	from := i - 1
	for !m.rounds[from].Before.Pods.OK {
		from++
	}
	rd := m.rounds[from]
	shift(&rd, t-(rd.Node.Start-rd.Start))
	m.rounds = slices.DeleteFunc(m.rounds, func(o record.Round) bool { return o.End >= rd.Start && o.Start <= rd.End })
	at := slices.IndexFunc(m.rounds, func(o record.Round) bool { return o.Start > rd.Start })
	if at < 0 {
		at = len(m.rounds)
	}
	m.rounds = slices.Insert(m.rounds, at, rd)
	return &m.rounds[at]
}

// waits are the moments from which the node counts, one for each kind of stop and for the last
// request.
var waits = []struct {
	name string
	row  func() script
	from float64 // the last request or restart
	step int
}{
	{"after our last request", row1, 5.2, 0},
	{"after an outage", row7, 50, 0},
	{"after the restart of the API server", row1, 460, 1},
	{"after the restart of the kubelet", row1, 820, 2},
}

func TestNodeCountsAfterEachWait(t *testing.T) {
	for _, w := range waits {
		for after, want := range map[int64]verdict{at(179): Y, at(180) - 1: Y, at(180): N, at(181): N} {
			m := build(t, w.row())
			m.getNothing("stray")
			rd := m.placeRound(at(w.from) + after)
			rd.Node.Items = extra("stray", "w2")(slices.Clone(rd.Node.Items))
			if got := m.judge(); runsVerdicts(got) != only(w.step, want) {
				t.Errorf("%s by %d: %+v", w.name, after, got.Steps)
			}
		}
	}
}
