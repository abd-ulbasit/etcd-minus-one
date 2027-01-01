package record

import (
	"strings"
	"testing"
)

func clusterOfEveryKind() (Run, []Line) {
	yes := true
	pod := Pod{Name: "keep", UID: "u", Version: "1", Marks: []string{}, TemplateMark: "w1", Phase: PhasePending, Deleting: true}
	empty := Lists{Pods: PodList{Asked: Asked{Start: 1, End: 2, OK: true}, Items: Pods{}},
		Objects: ObjectList{Resource: ResourceConfigMaps, Asked: Asked{Start: 1, End: 2, Error: "no <answer>"}, Items: ClusterObjects{}}}
	return run, []Line{
		Request{Start: 1, End: 2, Who: "one", Op: OpDelete, Resource: ResourcePods, Name: "a", Error: "x"},
		Round{Start: 1, End: 2, Before: empty, After: empty,
			Node:     NodeReading{Asked: Asked{Start: 1, End: 2, OK: true}, Items: NodePods{}},
			Programs: ProgramReading{Asked: Asked{Start: 1, End: 2, Error: "systemctl"}},
			Gets:     Gets{{Resource: ResourceConfigMaps, Name: "count", Asked: Asked{Start: 1, End: 2, Error: "x"}}}},
		Pair{Outage: WhatCopy, List: PodList{Asked: Asked{Start: 1, End: 2, OK: true}, Items: Pods{pod}},
			Get: Get{Resource: ResourcePods, Name: "keep", Asked: Asked{Start: 1, End: 2, OK: true}, Found: &yes, Pod: &pod}},
		Step{What: StepKubelet, Start: 1, Ready: 2},
		Outage{What: WhatCopy, Start: 1, Ready: 2},
	}
}

func alertsOfEveryKind() (Run, []Line) {
	return run, []Line{Reading{T: 1, Alerts: AlertList{{Name: "a", State: AlertPending, Object: "b"}}}}
}

func TestNilClusterListsAreWrittenAsEmpty(t *testing.T) {
	lists := Lists{Pods: PodList{Asked: Asked{Start: 1, End: 2, OK: true}},
		Objects: ObjectList{Resource: ResourceConfigMaps, Asked: Asked{Start: 1, End: 2, OK: true}}}
	got := Get{Resource: ResourceConfigMaps, Name: "count", Asked: Asked{Start: 1, End: 2, Error: "x"}}
	data := write(t, ClusterFile, run, []Line{Round{Start: 1, End: 2, Before: lists, After: lists, Gets: Gets{got},
		Node:     NodeReading{Asked: answered(1, 2), Items: NodePods{{Sandbox: "s", Name: "a", UID: "u"}}},
		Programs: ProgramReading{Asked: Asked{Start: 1, End: 2, Error: "x"}}}})
	for _, want := range []string{`"items":[]`, `"containers":[]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
	data = write(t, ClusterFile, run, []Line{Round{Start: 1, End: 2, Before: lists, After: lists, Gets: Gets{got},
		Node:     NodeReading{Asked: Asked{Start: 1, End: 2, Error: "x"}},
		Programs: ProgramReading{Asked: Asked{Start: 1, End: 2, Error: "x"}}}})
	if !strings.Contains(string(data), `"node":{"start":1,"end":2,"ok":false,"error":"x","items":[]}`) {
		t.Errorf("wrote %s", data)
	}
	data = write(t, AlertsFile, run, []Line{Reading{T: 1}})
	if !strings.Contains(string(data), `"alerts":[]`) {
		t.Errorf("wrote %s", data)
	}
}

// What the reader refuses, the writer refuses too. Marks and bytes are what only code can get wrong.
func TestTheWriterRefusesWrongClusterLines(t *testing.T) {
	asked := Asked{Start: 1, End: 2, OK: true}
	pair := func(pod Pod) Line {
		return Pair{Outage: WhatCopy, Get: Get{Resource: ResourcePods, Name: "a", Asked: asked, Found: new(bool)},
			List: PodList{Asked: asked, Items: Pods{pod}}}
	}
	pod := Pod{Name: "a", UID: "u", Version: "1", Marks: []string{}, Phase: PhaseRunning}
	change := func(edit func(*Pod)) Line {
		p := pod
		edit(&p)
		return pair(p)
	}
	request := Request{Start: 1, End: 2, Who: "one", Op: OpCreate, Resource: ResourcePods, Name: "a", Mark: "w1", OK: true, Version: "1"}
	with := func(edit func(*Request)) Line {
		r := request
		edit(&r)
		return r
	}
	for name, line := range map[string]Line{
		"a Pod without marks":   change(func(p *Pod) { p.Marks = nil }),
		"name bytes":            change(func(p *Pod) { p.Name = "\xff" }),
		"uid bytes":             change(func(p *Pod) { p.UID = "\xff" }),
		"version bytes":         change(func(p *Pod) { p.Version = "\xff" }),
		"mark bytes":            change(func(p *Pod) { p.Marks = []string{"\xff"} }),
		"template mark bytes":   change(func(p *Pod) { p.TemplateMark = "\xff" }),
		"who bytes":             with(func(r *Request) { r.Who = "\xff" }),
		"request name bytes":    with(func(r *Request) { r.Name = "\xff" }),
		"request mark bytes":    with(func(r *Request) { r.Mark = "\xff" }),
		"request version bytes": with(func(r *Request) { r.Version = "\xff" }),
	} {
		var out strings.Builder
		w, err := NewWriter(&out, ClusterFile, run)
		if err != nil {
			t.Fatal(err)
		}
		if w.Add(line) == nil || w.End() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A reading that was ok has its six programs, and the writer says so too.
func TestTheWriterRefusesProgramsThatDoNotFitOK(t *testing.T) {
	_, lines := clusterOfEveryKind()
	for name, reading := range map[string]ProgramReading{
		"ok without programs":  {Asked: answered(1, 2)},
		"failed with programs": {Asked: Asked{Start: 1, End: 2, Error: "x"}, Programs: wantRound().Programs.Programs},
	} {
		round := lines[1].(Round)
		round.Programs = reading
		if err := round.check(); err == nil || !strings.Contains(err.Error(), "the six programs") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOtherBytesThatAreNotUTF8AreNotWritten(t *testing.T) {
	_, lines := clusterOfEveryKind()
	round := lines[1].(Round)
	good := NodePod{Sandbox: "s", Name: "a", UID: "u"}
	for name, edit := range map[string]func(*NodePod){
		"sandbox":   func(p *NodePod) { p.Sandbox = "\xff" },
		"name":      func(p *NodePod) { p.Name = "\xff" },
		"uid":       func(p *NodePod) { p.UID = "\xff" },
		"mark":      func(p *NodePod) { p.Mark = "\xff" },
		"container": func(p *NodePod) { p.Containers = Containers{{Name: "\xff", State: StateRunning}} },
	} {
		pod := good
		edit(&pod)
		line := round
		line.Node.Items = NodePods{pod}
		if err := line.check(); err == nil || !strings.Contains(err.Error(), "UTF-8") {
			t.Errorf("%s: %v", name, err)
		}
	}
	set := ClusterObject{Name: "a", UID: "u", Version: "1", Marks: []string{}, Rollout: &Rollout{Generation: 1, TemplateMark: "\xff"}}
	if err := set.check(ResourceDeployments); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("template mark: %v", err)
	}
	alert := Reading{T: 1, Alerts: AlertList{{Name: "a", State: AlertFiring, Object: "\xff"}}}
	if err := alert.check(); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("alert object: %v", err)
	}
	logFirst, _ := logOfEveryKind()
	logFirst.After = "\xff"
	if _, err := NewWriter(&strings.Builder{}, MinusFile, logFirst); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("after: %v", err)
	}
}
