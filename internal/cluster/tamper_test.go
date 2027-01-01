package cluster

import (
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A place is one of the four kinds of answer. A test plants its mistake in one of them.
type place string

const (
	beforeList place = "the list before"
	oneGet     place = "a get"
	afterList  place = "the list after"
	pairList   place = "the list of the pair after an outage"
	pairGet    place = "the get of the pair after an outage"
)

// roundOfStep is a round in each step in which every request was answered.
var roundOfStep = [steps]float64{302, 702, 1052}

// An edit is given what an answer shows of an object, nil for nothing, and says what it is to show.
type edit func(*record.Object) *record.Object

// tamper changes what one answer shows of one object. For a pair, step says which of the two.
func (m *made) tamper(t testing.TB, step int, where place, resource, name string, change edit) {
	t.Helper()
	switch where {
	case pairList:
		editPods(&m.pairs[step].List.Items, name, change)
		return
	case pairGet:
		editGet(&m.pairs[step].Get, change)
		return
	}
	i := slices.IndexFunc(m.rounds, func(rd record.Round) bool { return rd.Start == at(roundOfStep[step]) })
	rd := &m.rounds[i]
	lists := &rd.Before
	if where == afterList {
		lists = &rd.After
	}
	switch {
	case where == oneGet:
		j := slices.IndexFunc(rd.Gets, func(g record.Get) bool { return g.Resource == resource && g.Name == name })
		editGet(&rd.Gets[j], change)
	case resource == pods:
		editPods(&lists.Pods.Items, name, change)
	default:
		editObjects(&lists.Objects.Items, name, change)
	}
}

func editPods(items *record.Pods, name string, change edit) {
	var shown *record.Object
	i := slices.IndexFunc(*items, func(p record.Pod) bool { return p.Name == name })
	if i >= 0 {
		o := podObject((*items)[i])
		o.Marks = slices.Clone(o.Marks)
		shown = &o
		*items = slices.Delete(slices.Clone(*items), i, i+1)
	}
	if after := change(shown); after != nil {
		*items = append(slices.Clone(*items), pod(*after))
	}
}

func editObjects(items *record.ClusterObjects, name string, change edit) {
	var shown *record.Object
	if len(*items) > 0 {
		o := clusterObject((*items)[0])
		o.Marks = slices.Clone(o.Marks)
		shown, *items = &o, nil
	}
	if after := change(shown); after != nil {
		*items = record.ClusterObjects{object(*after)}
	}
}

func editGet(g *record.Get, change edit) {
	var shown *record.Object
	switch {
	case g.Pod != nil:
		o := podObject(*g.Pod)
		shown = &o
	case g.Object != nil:
		o := clusterObject(*g.Object)
		shown = &o
	}
	if shown != nil {
		shown.Marks = slices.Clone(shown.Marks)
	}
	after := change(shown)
	found := after != nil
	g.Found, g.Pod, g.Object = &found, nil, nil
	switch {
	case found && g.Resource == pods:
		p := pod(*after)
		g.Pod = &p
	case found:
		o := object(*after)
		g.Object = &o
	}
}

func gone(*record.Object) *record.Object { return nil }

// showAs shows the object with this version and these marks, whatever was there.
func showAs(name string, version int, marks ...string) edit {
	return func(*record.Object) *record.Object {
		slices.Sort(marks)
		return &record.Object{Name: name, Version: strconv.Itoa(version), Marks: append([]string{}, marks...)}
	}
}

func dropMark(mark string) edit {
	return func(o *record.Object) *record.Object {
		o.Marks = slices.DeleteFunc(o.Marks, func(m string) bool { return m == mark })
		return o
	}
}

func addMark(mark string) edit {
	return func(o *record.Object) *record.Object {
		o.Marks = append(o.Marks, mark)
		return o
	}
}

// versionOf is the version the store gave the change that was asked then.
func versionOf(t testing.TB, m *made, resource, name string, asked float64) int {
	t.Helper()
	for _, w := range m.writes {
		if w.Resource == resource && w.Name == name && w.Asked == at(asked) {
			n, err := strconv.Atoi(w.Version)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	}
	t.Fatalf("no write of %s %s at %v", resource, name, asked)
	return 0
}
