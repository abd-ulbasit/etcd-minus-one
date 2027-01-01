package cluster

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// answer is one get or list that was answered.
type answer struct {
	how        string // record.HowGet or record.HowList
	start, end int64
	resource   string
	name       string // of a get
	shows      []record.Object
}

// answers are all gets and lists that got an answer, by rounds. The pair after an outage counts as
// a round of its own.
func (r *run) answers() [][]answer {
	var rounds [][]answer
	for _, rd := range r.rounds {
		var all []answer
		for _, lists := range []record.Lists{rd.Before, rd.After} {
			all = addPodList(all, lists.Pods)
			all = addObjectList(all, lists.Objects)
		}
		for _, get := range rd.Gets {
			all = addGet(all, get)
		}
		rounds = append(rounds, all)
	}
	for _, p := range r.pairs {
		rounds = append(rounds, addGet(addPodList(nil, p.List), p.Get))
	}
	return rounds
}

func addPodList(all []answer, l record.PodList) []answer {
	if !l.OK {
		return all
	}
	a := answer{how: record.HowList, start: l.Start, end: l.End, resource: record.ResourcePods}
	for _, p := range l.Items {
		a.shows = append(a.shows, podObject(p))
	}
	return append(all, a)
}

func addObjectList(all []answer, l record.ObjectList) []answer {
	if !l.OK {
		return all
	}
	a := answer{how: record.HowList, start: l.Start, end: l.End, resource: l.Resource}
	for _, o := range l.Items {
		a.shows = append(a.shows, clusterObject(o))
	}
	return append(all, a)
}

func addGet(all []answer, g record.Get) []answer {
	if !g.OK {
		return all
	}
	a := answer{how: record.HowGet, start: g.Start, end: g.End, resource: g.Resource, name: g.Name}
	switch {
	case g.Pod != nil:
		a.shows = []record.Object{podObject(*g.Pod)}
	case g.Object != nil:
		a.shows = []record.Object{clusterObject(*g.Object)}
	}
	return append(all, a)
}

// podObject and clusterObject keep what question 1 looks at, in the form its rule for marks takes.
func podObject(p record.Pod) record.Object {
	return record.Object{Name: p.Name, Version: p.Version, Marks: p.Marks}
}

func clusterObject(o record.ClusterObject) record.Object {
	return record.Object{Name: o.Name, Version: o.Version, Marks: o.Marks}
}
