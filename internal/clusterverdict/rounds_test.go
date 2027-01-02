package clusterverdict

// What our client in the node asked and saw: a store that is always right, and a node that runs what
// it holds. A round begins every 25 seconds, and none during a stop or restart of ours.

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// stored is one object as the store holds it.
type stored struct {
	obj     object
	version int64
	marks   []string
	born    int // how many objects of the name there were before it
}

func (h stored) uid() string { return "u-" + h.obj.name + "-" + strconv.Itoa(h.born) }

// state is what the store holds at t.
func (f *fixture) state(t float64) map[object]stored {
	done := slices.Clone(f.changes)
	slices.SortStableFunc(done, func(a, b change) int { return cmp.Compare(a.made, b.made) })
	state, removed := map[object]stored{}, map[object]int{}
	for _, c := range done {
		if c.made > t {
			continue
		}
		if c.gone {
			delete(state, c.obj)
			removed[c.obj]++
			continue
		}
		h := stored{obj: c.obj, version: c.rev, marks: slices.Clone(state[c.obj].marks), born: removed[c.obj]}
		if h.marks == nil {
			h.marks = []string{}
		}
		if c.mark != "" {
			h.marks = append(h.marks, c.mark)
			slices.Sort(h.marks)
		}
		state[c.obj] = h
	}
	return state
}

// podNames are the names of all Pods of the run, in order.
func (f *fixture) podNames() []string {
	var names []string
	for _, c := range f.changes {
		if c.obj.resource == record.ResourcePods && !slices.Contains(names, c.obj.name) {
			names = append(names, c.obj.name)
		}
	}
	return names
}

// mark is the mark a Pod of the node was made with.
func (f *fixture) mark(h stored) string {
	switch {
	case h.obj == web0 && h.born == 0 && f.row.Number == 1, h.obj.name == "web-a":
		return "w1"
	case h.obj.name == "web-0", h.obj.name == "web-b", h.obj.name == "web-c":
		return "w2"
	}
	return "w1"
}

func asked(from, to float64) record.Asked {
	return record.Asked{Start: at(from), End: at(to), OK: true}
}

func podOf(h stored) record.Pod {
	return record.Pod{Name: h.obj.name, UID: h.uid(), Version: strconv.FormatInt(h.version, 10), Marks: h.marks,
		Phase: record.PhaseRunning, Ready: true}
}

func objectOf(h stored) record.ClusterObject {
	o := record.ClusterObject{Name: h.obj.name, UID: h.uid(), Version: strconv.FormatInt(h.version, 10),
		Marks: h.marks}
	if h.obj.resource != record.ResourceConfigMaps {
		o.Rollout = &record.Rollout{Wanted: 2, Generation: 1, ReadyReplicas: 2, UpdatedReplicas: 2}
	}
	return o
}

func (f *fixture) podList(from, to float64) record.PodList {
	state := f.state(from)
	list := record.PodList{Asked: asked(from, to)}
	for _, name := range f.podNames() {
		if h, there := state[object{record.ResourcePods, name}]; there {
			list.Items = append(list.Items, podOf(h))
		}
	}
	return list
}

func (f *fixture) objectList(from, to float64) record.ObjectList {
	o := object{f.row.Object.Resource, f.row.Object.Name}
	list := record.ObjectList{Resource: o.resource, Asked: asked(from, to)}
	if h, there := f.state(from)[o]; there {
		list.Items = record.ClusterObjects{objectOf(h)}
	}
	return list
}

func (f *fixture) get(o object, from, to float64) record.Get {
	h, there := f.state(from)[o]
	get := record.Get{Resource: o.resource, Name: o.name, Asked: asked(from, to), Found: &there}
	switch {
	case there && o.resource == record.ResourcePods:
		pod := podOf(h)
		get.Pod = &pod
	case there:
		object := objectOf(h)
		get.Object = &object
	}
	return get
}

func (f *fixture) node(from, to float64) record.NodeReading {
	reading := record.NodeReading{Asked: asked(from, to)}
	state := f.state(from)
	for _, name := range f.podNames() {
		if h, there := state[object{record.ResourcePods, name}]; there {
			reading.Items = append(reading.Items, record.NodePod{Sandbox: "s-" + h.uid(), Name: name, UID: h.uid(),
				Mark: f.mark(h), Containers: record.Containers{{Name: "pause", State: record.StateRunning}}})
		}
	}
	return reading
}

func (f *fixture) programs(from, to float64) record.ProgramReading {
	static := func(start float64) record.StaticPod {
		return record.StaticPod{State: record.StateRunning, Start: at(start)}
	}
	service := func(start float64) record.Service {
		return record.Service{State: record.ServiceActive, Start: at(start)}
	}
	p := record.Programs{Etcd: static(0.02), APIServer: static(0.03), ControllerManager: static(0.04),
		Scheduler: static(0.05), Kubelet: service(0.06), Minus: service(0.01)}
	for _, o := range f.outages {
		if at(from) >= o.Ready {
			p.Etcd.Start = o.Start + 1_000_000
		}
	}
	if from >= f.times.apiStart {
		p.APIServer.Attempt, p.APIServer.Start = 1, at(f.times.apiStart+30)
	}
	if from >= f.times.kubeletStart {
		p.Kubelet.Start = at(f.times.kubeletStart + 5)
	}
	return record.ProgramReading{Asked: asked(from, to), Programs: &p}
}

func (f *fixture) round(t float64) record.Round {
	lists := func(from float64) record.Lists {
		return record.Lists{Pods: f.podList(from, from+0.05), Objects: f.objectList(from+0.05, from+0.1)}
	}
	r := record.Round{Start: at(t), End: at(t + 0.9), Before: lists(t), After: lists(t + 0.7),
		Node: f.node(t+0.5, t+0.55), Programs: f.programs(t+0.6, t+0.65)}
	r.Gets = append(r.Gets, f.get(object{f.row.Object.Resource, f.row.Object.Name}, t+0.15, t+0.2))
	for _, name := range f.podNames() {
		r.Gets = append(r.Gets, f.get(object{record.ResourcePods, name}, t+0.25, t+0.3))
	}
	return r
}

// stopped says that a round that starts at t would reach into a stop or restart of ours.
func (f *fixture) stopped(t float64) bool {
	stops := [][2]int64{{at(f.times.apiStart), at(f.times.apiReady)},
		{at(f.times.kubeletStart), at(f.times.kubeletReady)}}
	for _, o := range f.outages {
		stops = append(stops, [2]int64{o.Start, o.Ready})
	}
	return slices.ContainsFunc(stops, func(s [2]int64) bool { return at(t+0.9) > s[0] && at(t) < s[1] })
}

// roundStarts are every 25 seconds, and the last round ends with the run.
func (f *fixture) roundStarts() []float64 {
	var starts []float64
	for t := 2.0; t < f.times.end-2; t += 25 {
		if !f.stopped(t) {
			starts = append(starts, t)
		}
	}
	return append(starts, f.times.end-0.9)
}

func (f *fixture) makeCluster() {
	f.cluster = nil
	for _, c := range f.changes {
		if c.mark == "" {
			continue
		}
		op := record.OpUpdate
		if c.verb == "create" {
			op = record.OpCreate
		}
		f.cluster = append(f.cluster, record.Request{Start: at(c.from - 0.01), End: at(c.to + 0.01), Who: "one",
			Op: op, Resource: c.obj.resource, Name: c.obj.name, Mark: c.mark, OK: true,
			Version: strconv.FormatInt(c.rev, 10)})
	}
	for _, o := range f.outages {
		f.cluster = append(f.cluster, o)
		ready := float64(o.Ready-at(0)) / 1e6
		f.cluster = append(f.cluster, record.Pair{Outage: o.What, List: f.podList(ready-0.2, ready-0.1),
			Get: f.get(keep, ready-0.1, ready)})
	}
	for _, t := range f.roundStarts() {
		f.cluster = append(f.cluster, f.round(t))
	}
	f.cluster = append(f.cluster,
		record.Step{What: record.StepAPIServer, Start: at(f.times.apiStart), Ready: at(f.times.apiReady)},
		record.Step{What: record.StepKubelet, Start: at(f.times.kubeletStart), Ready: at(f.times.kubeletReady)})
}
