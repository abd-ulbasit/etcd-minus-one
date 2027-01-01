package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// shows is what one answer shows of an object: nothing, or a UID at a version.
type shows struct{ uid, version string }

var nothing = shows{}

// other is a Pod that no node runs: what is shown of it in one round alone is no difference that
// counts between the node and the lists.
const other = "other"

// setPod makes a list or get show the Pod like this, or not at all.
func setPod(items record.Pods, name string, s shows) record.Pods {
	items = slices.DeleteFunc(slices.Clone(items), func(p record.Pod) bool { return p.Name == name })
	if s != nothing {
		items = append(items, record.Pod{Name: name, UID: s.uid, Version: s.version, Marks: []string{},
			Phase: record.PhaseRunning})
	}
	return items
}

func setGet(g *record.Get, s shows) {
	found := s != nothing
	g.Found, g.Pod, g.Object = &found, nil, nil
	switch {
	case found && g.Resource == pods:
		g.Pod = &setPod(nil, g.Name, s)[0]
	case found:
		g.Object = &record.ClusterObject{Name: g.Name, UID: s.uid, Version: s.version, Marks: []string{}}
	}
}

// answersOf makes the three answers of a round about one object show these.
func answersOf(rd *record.Round, resource string, before, get, after shows) {
	rd.Gets = slices.Clone(rd.Gets)
	if resource != pods {
		setGet(&rd.Gets[0], get)
		for _, l := range []struct {
			list *record.ObjectList
			s    shows
		}{{&rd.Before.Objects, before}, {&rd.After.Objects, after}} {
			l.list.Items = nil
			if l.s != nothing {
				l.list.Items = record.ClusterObjects{{Name: "web", UID: l.s.uid, Version: l.s.version, Marks: []string{}}}
			}
		}
		return
	}
	rd.Before.Pods.Items = setPod(rd.Before.Pods.Items, other, before)
	rd.After.Pods.Items = setPod(rd.After.Pods.Items, other, after)
	i := slices.IndexFunc(rd.Gets, func(g record.Get) bool { return g.Resource == pods && g.Name == other })
	setGet(&rd.Gets[i], get)
}

type getCase struct {
	before, get, after shows
	want               verdict
}

// getCases are the lines of the table in the issue.
func getCases() []getCase {
	a := func(version string) shows { return shows{"a", version} }
	b := func(version string) shows { return shows{"b", version} }
	c := func(version string) shows { return shows{"c", version} }
	var all []getCase
	both := func(before, after shows, get map[shows]verdict) {
		for g, want := range get {
			all = append(all, getCase{before, g, after, want})
		}
	}
	both(a("500"), a("510"), map[shows]verdict{nothing: N, a("499"): N, a("500"): Y, a("505"): Y, a("510"): Y,
		a("511"): N, b("505"): N})
	both(a("500"), nothing, map[shows]verdict{nothing: Y, a("499"): N, a("500"): Y, a("501"): Y, b("500"): N})
	both(nothing, a("510"), map[shows]verdict{nothing: Y, a("509"): Y, a("510"): Y, a("511"): N, b("510"): N})
	both(a("500"), b("510"), map[shows]verdict{nothing: Y, a("499"): N, a("500"): Y, a("600"): Y, b("510"): Y,
		b("511"): N, b("1"): Y, c("505"): N})
	both(nothing, nothing, map[shows]verdict{nothing: Y, a("500"): N})
	// Versions are whole numbers, of any length.
	both(a("999"), a("1000"), map[shows]verdict{a("1000"): Y, a("999"): Y})
	both(a("99999999999999999999"), a("100000000000000000000"), map[shows]verdict{a("100000000000000000000"): Y})
	// No number: nobody can say.
	both(a("500"), a("510"), map[shows]verdict{a("x"): C})
	both(a("x"), a("510"), map[shows]verdict{a("505"): C})
	both(a("500"), a("+510"), map[shows]verdict{a("505"): C})
	return all
}

func TestGetAndList(t *testing.T) {
	for _, resource := range []string{pods, sets} {
		for step, second := range roundOfStep {
			for _, c := range getCases() {
				m := build(t, row1())
				m.getNothing(other)
				answersOf(m.roundAt(second), resource, c.before, c.get, c.after)
				got := m.judge()
				if agreesVerdicts(got) != only(step, c.want) {
					t.Errorf("%s in step %d, %+v: %+v", resource, step+1, c, got.Steps[step].Agrees)
				}
			}
		}
	}
}

func TestGetAndListReason(t *testing.T) {
	m := build(t, row1())
	answersOf(m.roundAt(302), sets, shows{"a", "500"}, shows{"b", "505"}, shows{"a", "510"})
	reason := m.judge().Steps[0].Agrees.Reason
	for _, part := range []string{"302000000", "statefulsets web", "a at 500", "b at 505", "a at 510"} {
		if !strings.Contains(reason, part) {
			t.Errorf("%q lacks %q", reason, part)
		}
	}
	m = build(t, row1())
	answersOf(m.roundAt(302), sets, shows{"a", "500"}, nothing, shows{"a", "510"})
	if reason = m.judge().Steps[0].Agrees.Reason; !strings.Contains(reason, "the get nothing") {
		t.Error(reason)
	}
}

// differing puts into a round a get that no list bears out.
func differing(rd *record.Round, resource string) {
	answersOf(rd, resource, shows{"a", "500"}, shows{"b", "505"}, shows{"a", "510"})
}

// listedAt moves a round so that its first list of this resource is asked at t.
func (m *made) listedAt(resource string, t int64) *record.Round {
	// The node is read 550 ms into a round of the made up run, and the objects are listed 100 ms in.
	offset := at(0.55)
	if resource != pods {
		offset = at(0.45)
	}
	return m.placeRound(t + offset)
}

// Get and list are compared from 30 seconds after our last request, which is answered at 5.2. A
// restart starts no new wait.
func TestGetAndListFrom30Seconds(t *testing.T) {
	cases := map[int64]verdict{at(34.2): Y, at(35.2) - 1: Y, at(35.2): N, at(36.2): N}
	for _, resource := range []string{pods, sets} {
		for asked, want := range cases {
			m := build(t, row1())
			m.getNothing(other)
			differing(m.listedAt(resource, asked), resource)
			if got := m.judge(); agreesVerdicts(got) != only(0, want) {
				t.Errorf("%s listed at %d: %+v", resource, asked, got.Steps[0].Agrees)
			}
		}
		for step, ready := range map[int]float64{1: 460, 2: 820} {
			m := build(t, row1())
			m.getNothing(other)
			differing(m.listedAt(resource, at(ready+1)), resource)
			if got := m.judge(); agreesVerdicts(got) != only(step, N) {
				t.Errorf("%s after the restart at %v: %+v", resource, ready, got.Steps[step].Agrees)
			}
		}
	}
}

// A list or get that failed while we had the program stopped is no answer, and compared with none.
func TestNothingToCompare(t *testing.T) {
	failed := func(a record.Asked) record.Asked { return record.Asked{Start: a.Start, End: a.End, Error: "refused"} }
	list := func(l *record.ObjectList) { *l = record.ObjectList{Resource: sets, Asked: failed(l.Asked)} }
	fails := map[string]func(*record.Round){
		"nothing":         func(*record.Round) {},
		"the list before": func(rd *record.Round) { list(&rd.Before.Objects) },
		"the list after":  func(rd *record.Round) { list(&rd.After.Objects) },
		"the get": func(rd *record.Round) {
			rd.Gets[0] = record.Get{Resource: sets, Name: "web", Asked: failed(rd.Gets[0].Asked)}
		},
	}
	for name, fail := range fails {
		m := build(t, row1())
		// A round that was answered, moved into the restart of the API server.
		rd := *m.roundAt(302)
		shift(&rd, at(402))
		rd.Node, rd.Programs = m.roundAt(402).Node, m.roundAt(402).Programs
		differing(&rd, sets)
		fail(&rd)
		*m.roundAt(402) = rd
		want := Y
		if name == "nothing" {
			want = N
		}
		if got := m.judge().Steps[1].Agrees; got.Verdict != want {
			t.Errorf("%s failed: %+v", name, got)
		}
	}
}

// A list of the Pods that was not answered is compared with no get, before or after.
func TestNoPodListToCompare(t *testing.T) {
	for name, fail := range map[string]func(*record.Round) *record.PodList{
		"the list before": func(rd *record.Round) *record.PodList { return &rd.Before.Pods },
		"the list after":  func(rd *record.Round) *record.PodList { return &rd.After.Pods },
	} {
		m := build(t, row1())
		m.getNothing(other)
		rd := m.roundAt(302)
		// The get shows a UID that neither list has, so it fits neither of them.
		answersOf(rd, pods, shows{"a", "500"}, shows{"b", "505"}, shows{"a", "510"})
		list := fail(rd)
		*list = record.PodList{Asked: list.Asked}
		list.OK = false
		for _, c := range comparisons(*rd) {
			if c.result.Verdict != Y {
				t.Errorf("%s failed: %+v", name, c.result)
			}
		}
	}
}

// A later get that fits does not make up for one that does not.
func TestWrongGetThenARightOne(t *testing.T) {
	m := build(t, row1())
	m.getNothing(other)
	rd := m.roundAt(302)
	answersOf(rd, pods, nothing, nothing, nothing)
	keep := slices.IndexFunc(rd.Gets, func(g record.Get) bool { return g.Resource == pods && g.Name == "keep" })
	setGet(&rd.Gets[keep], nothing)
	if got := m.judge().Steps[0].Agrees; got.Verdict != N {
		t.Errorf("%+v", got)
	}
}

// A version that is no number is seen also when the list before shows nothing.
func TestNoNumberAfterNothing(t *testing.T) {
	if got := between(nil, &instance{"a", "x"}, &instance{"a", "510"}); got.Verdict != C {
		t.Errorf("%+v", got)
	}
}

// Each comparison belongs to the step of its own lists. A round that a restart begins in the middle
// of is refused, so the two can differ only in what is asked at the very moment it begins.
func TestRoundOfTwoStepsIsComparedInBoth(t *testing.T) {
	m := build(t, row1())
	m.restarts[0].Start = at(397.9)
	rd := m.roundAt(397)
	for _, a := range []*record.Asked{&rd.Before.Objects.Asked, &rd.Node.Asked, &rd.Programs.Asked,
		&rd.After.Pods.Asked, &rd.After.Objects.Asked} {
		a.Start, a.End = at(397.9), at(397.9)
	}
	differing(rd, sets)
	if got := m.judge(); got.Steps[1].Agrees.Verdict != N {
		t.Errorf("%+v", got.Steps[1].Agrees)
	}
}
