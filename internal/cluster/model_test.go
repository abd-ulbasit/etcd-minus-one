package cluster

import (
	"cmp"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// A made up run is a store that is always right and a client that asks it. Times are in seconds.
// The API server is restarted from 400 to 460, the kubelet from 800 to 820, and the run ends at
// 1200, so that each step lasts long enough for the node to count. A round begins at 2, 7, 12 and
// so on and takes 0.9.

const (
	pods = record.ResourcePods
	cms  = record.ResourceConfigMaps
	sets = record.ResourceStatefulSets
	deps = record.ResourceDeployments
)

func at(seconds float64) int64 { return int64(seconds*1e6 + 0.5) }

// change is one write the store takes. It takes effect at effect, in the order of the effects.
type change struct {
	resource, name           string
	asked, effect, confirmed float64
	gone                     bool
	mark                     string // of a request of ours, "" for a write of another program
	version                  int
}

// ours is a request of ours: it is both a change and a line of the file.
func ours(resource, name, mark string, asked float64) change {
	return change{resource: resource, name: name, mark: mark, asked: asked, effect: asked + 0.1, confirmed: asked + 0.2}
}

// theirs is a write of another program.
func theirs(resource, name string, asked float64) change {
	return change{resource: resource, name: name, asked: asked, effect: asked + 0.1, confirmed: asked + 0.2}
}

func removal(resource, name string, asked float64) change {
	c := theirs(resource, name, asked)
	c.gone = true
	return c
}

// numbered gives every change a version, in the order of the effects, ten apart so that a test
// has numbers in between.
func numbered(changes []change) []change {
	changes = slices.Clone(changes)
	slices.SortStableFunc(changes, func(a, b change) int { return cmp.Compare(a.effect, b.effect) })
	// A change that a test gave its number keeps it and moves no other.
	next := 100
	for i := range changes {
		if changes[i].version == 0 {
			changes[i].version, next = next, next+10
		}
	}
	return changes
}

// stateAt is what the store holds at t.
func stateAt(changes []change, t float64) map[id]record.Object {
	state := map[id]record.Object{}
	for _, c := range changes {
		if c.effect > t {
			continue
		}
		key := id{c.resource, c.name}
		if c.gone {
			delete(state, key)
			continue
		}
		marks := slices.Clone(state[key].Marks)
		if marks == nil {
			marks = []string{}
		}
		if c.mark != "" {
			marks = append(marks, c.mark)
			slices.Sort(marks)
		}
		state[key] = record.Object{Name: c.name, Version: strconv.Itoa(c.version), Marks: marks}
	}
	return state
}

// made is a made up run, in pieces that a test can change.
type made struct {
	row      rows.ClusterRow
	requests []record.Request
	rounds   []record.Round
	pairs    []record.Pair
	restarts []record.Step
	outages  []record.Outage
	writes   []Write
	// planted is the round of each step in which tamper changes an answer.
	planted [steps]float64
}

func (m *made) judge() Report { return Judge(m.cluster(), m.writes, m.row) }

func (m *made) cluster() record.Cluster {
	var lines []record.ClusterLine
	for _, q := range m.requests {
		lines = append(lines, q)
	}
	for _, o := range m.outages {
		lines = append(lines, o)
	}
	for _, p := range m.pairs {
		lines = append(lines, p)
	}
	for _, rd := range m.rounds {
		lines = append(lines, rd)
	}
	for _, s := range m.restarts {
		lines = append(lines, s)
	}
	return record.Cluster{Lines: lines}
}

type script struct {
	number  int
	changes []change
	outages []record.Outage
	// when says at which moment of [start, end] an answer reads the store. nil is its start.
	when func(start, end float64) float64
}

// build makes the run: the rounds, the pairs after the outages and the lines of the requests.
func build(t testing.TB, s script) *made {
	row, err := rows.ClusterByNumber(s.number)
	if err != nil {
		t.Fatal(err)
	}
	m := &made{row: row, outages: s.outages, planted: roundOfStep, restarts: []record.Step{
		{What: record.StepAPIServer, Start: at(400), Ready: at(460)},
		{What: record.StepKubelet, Start: at(800), Ready: at(820)}}}
	changes := numbered(s.changes)
	var podNames []string
	for _, c := range changes {
		version := strconv.Itoa(c.version)
		m.writes = append(m.writes, Write{c.resource, c.name, version, at(c.asked), at(c.confirmed), c.gone})
		if c.mark != "" {
			m.requests = append(m.requests, record.Request{Start: at(c.asked), End: at(c.confirmed), Who: "one",
				Op: record.OpUpdate, Resource: c.resource, Name: c.name, Mark: c.mark, OK: true, Version: version})
		}
		if c.resource == pods && !slices.Contains(podNames, c.name) {
			podNames = append(podNames, c.name)
		}
	}
	client := &client{m: m, s: s, changes: changes, pods: podNames, states: map[int]map[id]record.Object{}}
	for second := 2; second < 1200; second += 5 {
		m.rounds = append(m.rounds, client.round(float64(second)))
	}
	for _, o := range s.outages {
		ready := float64(o.Ready) / 1e6
		m.pairs = append(m.pairs, record.Pair{Outage: o.What,
			List: client.podList(ready-0.2, ready-0.1), Get: client.get(pods, "keep", ready-0.1, ready)})
	}
	return m
}

type client struct {
	m       *made
	s       script
	changes []change
	pods    []string
	// states keeps what the store holds, by the number of changes that had taken effect.
	states map[int]map[id]record.Object
}

// at is stateAt, worked out once for each state. The changes are in the order of their effects.
func (c *client) at(moment float64) map[id]record.Object {
	taken, _ := slices.BinarySearchFunc(c.changes, moment, func(x change, t float64) int {
		if x.effect > t {
			return 1
		}
		return -1
	})
	if c.states[taken] == nil {
		c.states[taken] = stateAt(c.changes, moment)
	}
	return c.states[taken]
}

// asked answers a request made from start to end: it fails while we have a program stopped.
func (c *client) asked(start, end float64, pair bool) (record.Asked, map[id]record.Object) {
	asked := record.Asked{Start: at(start), End: at(end), OK: true}
	api := c.m.restarts[0]
	stopped := at(start) >= api.Start && at(end) <= api.Ready
	for _, o := range c.m.outages {
		stopped = stopped || !pair && at(start) >= o.Start && at(end) <= o.Ready
	}
	if stopped {
		asked.OK, asked.Error = false, "refused"
		return asked, nil
	}
	return asked, c.at(c.moment(start, end))
}

// moment is when a request made from start to end reads the store.
func (c *client) moment(start, end float64) float64 {
	if c.s.when != nil {
		return c.s.when(start, end)
	}
	return start
}

func pod(o record.Object) record.Pod {
	return record.Pod{Name: o.Name, UID: "u-" + o.Name, Version: o.Version, Marks: o.Marks, Phase: record.PhaseRunning}
}

func object(o record.Object) record.ClusterObject {
	return record.ClusterObject{Name: o.Name, UID: "u-" + o.Name, Version: o.Version, Marks: o.Marks}
}

func (c *client) podList(start, end float64) record.PodList {
	asked, state := c.asked(start, end, true)
	list := record.PodList{Asked: asked}
	for _, name := range c.pods {
		if o, there := state[id{pods, name}]; there {
			p := pod(o)
			p.UID = uid(c.changes, name, c.moment(start, end))
			list.Items = append(list.Items, p)
		}
	}
	return list
}

func (c *client) objectList(start, end float64) record.ObjectList {
	asked, state := c.asked(start, end, false)
	list := record.ObjectList{Resource: c.m.row.Object.Resource, Asked: asked}
	if o, there := state[id{list.Resource, c.m.row.Object.Name}]; there {
		list.Items = record.ClusterObjects{object(o)}
	}
	return list
}

func (c *client) get(resource, name string, start, end float64) record.Get {
	asked, state := c.asked(start, end, resource == pods)
	get := record.Get{Resource: resource, Name: name, Asked: asked}
	if !asked.OK {
		return get
	}
	o, there := state[id{resource, name}]
	get.Found = &there
	switch {
	case there && resource == pods:
		p := pod(o)
		p.UID = uid(c.changes, name, c.moment(start, end))
		get.Pod = &p
	case there:
		p := object(o)
		get.Object = &p
	}
	return get
}

func (c *client) round(t float64) record.Round {
	lists := func(from float64) record.Lists {
		return record.Lists{Pods: c.podList(from, from+0.1), Objects: c.objectList(from+0.1, from+0.2)}
	}
	rd := record.Round{Start: at(t), End: at(t + 0.9), Before: lists(t), After: lists(t + 0.7),
		Node: c.node(t+0.55, t+0.6), Programs: c.programs(t+0.6, t+0.65)}
	// A list of the Pods and a get of one fail during a restart and an outage alike.
	api := c.m.restarts[0]
	stopped := at(t) >= api.Start && at(t+0.9) <= api.Ready
	for _, o := range c.m.outages {
		stopped = stopped || at(t) >= o.Start && at(t+0.9) <= o.Ready
	}
	if stopped {
		rd.Before.Pods = record.PodList{Asked: rd.Before.Objects.Asked}
		rd.After.Pods = record.PodList{Asked: rd.After.Objects.Asked}
	}
	rd.Gets = append(rd.Gets, c.get(c.m.row.Object.Resource, c.m.row.Object.Name, t+0.2, t+0.3))
	for i, name := range c.pods {
		get := c.get(pods, name, t+0.3+0.05*float64(i), t+0.35+0.05*float64(i))
		if stopped {
			get = record.Get{Resource: pods, Name: name, Asked: rd.Before.Objects.Asked}
		}
		rd.Gets = append(rd.Gets, get)
	}
	return rd
}

// runsVerdicts are the three answers to question 5.
func runsVerdicts(r Report) [steps]verdict {
	var all [steps]verdict
	for i, s := range r.Steps {
		all[i] = s.Runs.Verdict
	}
	return all
}

// verdicts are the three answers to question 1.
func verdicts(r Report) [steps]verdict {
	var all [steps]verdict
	for i, s := range r.Steps {
		all[i] = s.Confirmed.Verdict
	}
	return all
}

type verdict = questions.Verdict

const (
	Y = questions.Yes
	N = questions.No
	C = questions.CannotJudge
)

// only is yes everywhere but in one step.
func only(step int, v verdict) [steps]verdict {
	all := [steps]verdict{Y, Y, Y}
	all[step] = v
	return all
}
