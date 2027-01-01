package cluster

import (
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// target is an object of a good run that a mistake is planted on.
type target struct {
	row            func() script
	resource, name string
	marks          []string // what a right answer shows once every request was answered
}

var targets = []target{
	{row1, pods, "keep", []string{"w1"}},
	{row1, sets, "web", []string{"w1", "w2"}},
	{row4, cms, "ghost", []string{"w1"}},
	{row4, pods, "reader", []string{"w1"}},
	{row5, deps, "web", []string{"w1", "w2", "w3"}},
	{row7Twin, cms, "count", []string{"w1", "w2", "w3", "w4", "w5", "w6"}},
	{row7Twin, pods, "ghost", []string{"w1"}},
}

// mistake is what one answer is made to show, and the verdict that must follow.
type mistake struct {
	name  string
	extra []change // writes that the good run gets besides its own
	// make says what to show, given the highest version the object had at the time.
	make func(latest int) edit
	want questions.Verdict
}

// plant puts the mistake into one answer of a fresh run and wants its verdict for that step alone.
func plant(t *testing.T, o target, m mistake, step int, where place, pair int) {
	t.Helper()
	s := o.row()
	s.changes = append(s.changes, m.extra...)
	made := build(t, s)
	asked, which := roundOfStep[step], step
	if where == pairList || where == pairGet {
		asked, which = float64(made.outages[pair].Ready)/1e6, pair
	}
	latest := 0
	for _, w := range made.writes {
		if w.Resource == o.resource && w.Name == o.name && w.Confirmed < at(asked) {
			n, err := strconv.Atoi(w.Version)
			if err != nil {
				t.Fatal(err)
			}
			latest = max(latest, n)
		}
	}
	name := o.name
	if where == pairGet {
		name = made.pairs[pair].Get.Name
	}
	made.tamper(t, which, where, o.resource, name, m.make(latest))
	report := made.judge()
	if got := verdicts(report); got != only(step, m.want) {
		t.Errorf("%s %s, %s in %s of step %d: got %+v", o.resource, o.name, m.name, where, step+1, report.Steps)
	}
	if reason := report.Steps[step].Confirmed.Reason; (reason == "") != (m.want == Y) {
		t.Errorf("%s: reason %q", m.name, reason)
	}
}

// everywhere tries a mistake in each list and get of each step and, for a Pod of row 7, in the pairs.
func everywhere(t *testing.T, o target, m mistake) {
	t.Helper()
	for step := range steps {
		for _, where := range []place{beforeList, oneGet, afterList} {
			plant(t, o, m, step, where, 0)
		}
	}
	if o.resource != pods || o.row().number != 7 {
		return
	}
	// The pair after the copy is before ghost was made, so only the second shows it.
	if o.name == "keep" {
		plant(t, o, m, 0, pairList, 0)
		plant(t, o, m, 0, pairGet, 0)
	}
	plant(t, o, m, 0, pairList, 1)
	if o.name == "keep" {
		plant(t, o, m, 0, pairGet, 1)
	}
}

// keepOfRow7 is keep in the row that has pairs.
var keepOfRow7 = target{row7Twin, pods, "keep", []string{"w1"}}

func TestMissingMarksAndObjects(t *testing.T) {
	for _, o := range append(targets, keepOfRow7) {
		everywhere(t, o, mistake{name: "the object missing", make: func(int) edit { return gone }, want: N})
		for _, mark := range o.marks {
			everywhere(t, o, mistake{name: "without " + mark, make: func(int) edit { return dropMark(mark) }, want: N})
		}
		everywhere(t, o, mistake{name: "a mark nobody asked for", want: N,
			make: func(int) edit { return addMark("w8") }})
		markNotBegun(t, o)
	}
}

// markNotBegun shows the mark of a write of ours that is asked only after the answer. Such a
// request starts the wait for the node anew, so the answers are early ones in their step.
func markNotBegun(t *testing.T, o target) {
	t.Helper()
	for step, second := range []float64{72, 462, 822} {
		s := o.row()
		s.changes = append(s.changes, ours(o.resource, o.name, "w9", second+8))
		for _, where := range []place{beforeList, oneGet, afterList, pairList, pairGet} {
			pair := where == pairList || where == pairGet
			// As in everywhere, the pairs are those of row 7 that show the object.
			if pair && (step > 0 || o.row().number != 7 || o.resource != pods || where == pairGet && o.name != "keep") {
				continue
			}
			m := build(t, s)
			m.planted[step] = second
			i := step
			if pair {
				i = 1
			}
			name := o.name
			m.tamper(t, i, where, o.resource, name, addMark("w9"))
			// The later request leaves other steps without a round that counts.
			if got := m.judge(); got.Steps[step].Confirmed.Verdict != N {
				t.Errorf("%s %s, not begun, in %s of step %d: %+v", o.resource, o.name, where, step+1, got.Steps[step])
			}
		}
	}
}

// at0 shows the object with its marks at a version near the latest.
func at0(offset int) func(int) edit {
	return func(latest int) edit {
		return func(o *record.Object) *record.Object {
			o.Version = strconv.Itoa(latest + offset)
			return o
		}
	}
}

func TestVersions(t *testing.T) {
	for _, o := range append(targets, keepOfRow7) {
		// A write of the object one number below, long replaced.
		before := theirs(o.resource, o.name, 0.3)
		before.version = highest(t, build(t, o.row()), o) - 1
		everywhere(t, o, mistake{name: "one lower", extra: []change{before}, make: at0(-1), want: N})
		everywhere(t, o, mistake{name: "the same", make: at0(0), want: Y})
		everywhere(t, o, mistake{name: "a version no write has", make: at0(1), want: C})
		everywhere(t, o, mistake{name: "no number", want: C, make: func(int) edit {
			return func(o *record.Object) *record.Object { o.Version = "+7"; return o }
		}})
	}
}

// highest is the highest number that a write of the object has.
func highest(t *testing.T, m *made, o target) int {
	t.Helper()
	latest := 0
	for _, w := range m.writes {
		n, err := strconv.Atoi(w.Version)
		if err != nil {
			t.Fatal(err)
		}
		if w.Resource == o.resource && w.Name == o.name {
			latest = max(latest, n)
		}
	}
	return latest
}

// A write of another program one number higher, under way while the answers are read: the object
// may be shown with it.
func TestOneHigher(t *testing.T) {
	for _, o := range append(targets, keepOfRow7) {
		base := build(t, o.row())
		latest := highest(t, base, o)
		// Asked before every answer in which it is shown, and confirmed after all of them. It
		// takes effect too late for the good run to show it.
		other := change{resource: o.resource, name: o.name, asked: 13.5, effect: 5000, confirmed: 5001,
			version: latest + 1}
		s := o.row()
		for step := range steps {
			made := build(t, script{number: s.number, outages: s.outages, changes: append(s.changes, other)})
			for _, where := range []place{beforeList, oneGet, afterList} {
				made.tamper(t, step, where, o.resource, o.name, at0(0)(latest+1))
			}
			if got := verdicts(made.judge()); got != only(0, Y) {
				t.Errorf("%s %s in step %d: %+v", o.resource, o.name, step+1, made.judge().Steps)
			}
		}
	}
}

// Two writes with numbers of three and of four figures: as text, 999 is above 1000.
func TestVersionsAreNumbers(t *testing.T) {
	first, second := theirs(pods, "web-0", 12), theirs(pods, "web-0", 13)
	first.version, second.version = 999, 1000
	o := target{row1, pods, "web-0", nil}
	everywhere(t, o, mistake{name: "999 after 1000", extra: []change{first, second}, want: N, make: at0(-1)})
}

// A write of the same name and another kind is of another object.
func TestSameNameOtherKind(t *testing.T) {
	s := row1()
	high := ours(cms, "keep", "w7", 20)
	high.version = 5000
	s.changes = append(s.changes, high, removal(pods, "web", 21))
	if got := verdicts(build(t, s).judge()); got != only(0, Y) {
		t.Fatal(got)
	}
}

// The scheduler, the controller and the kubelet write a Pod as we do not. Each of their writes
// counts like one of ours.
func TestWritesOfOthers(t *testing.T) {
	o := target{row5, pods, "web-b", nil}
	for _, who := range []string{"the controller", "the scheduler", "the kubelet"} {
		// The number that is shown is one that an earlier write of it has.
		before := theirs(pods, "web-b", 13)
		before.version = 499
		last := []change{before, theirs(pods, "web-b", 14)}
		last[1].version = 500
		everywhere(t, o, mistake{name: "one lower than the write of " + who, extra: last, want: N, make: at0(-1)})
	}
}

func TestRemovals(t *testing.T) {
	removed := target{row5, pods, "web-a", nil}
	base := build(t, row5())
	created := versionOf(t, base, pods, "web-a", 3.3)
	deleted := versionOf(t, base, pods, "web-a", 10)
	everywhere(t, removed, mistake{name: "shown after its removal, as it was", want: N,
		make: func(int) edit { return showAs("web-a", created) }})
	// No write left the object there at these numbers, so nobody can say what was shown.
	for name, version := range map[string]int{"at the removal's number": deleted, "at a number nobody has": deleted + 1} {
		everywhere(t, removed, mistake{name: "shown after its removal, " + name, want: C,
			make: func(int) edit { return showAs("web-a", version) }})
	}
	// Made again meanwhile, and the new one is shown.
	again := row5()
	again.changes = append(again.changes, theirs(pods, "web-a", 12))
	if got := verdicts(build(t, again).judge()); got != only(0, Y) {
		t.Fatal(got)
	}
	everywhere(t, removed, mistake{name: "the new one missing", extra: []change{theirs(pods, "web-a", 12)},
		make: func(int) edit { return gone }, want: N})
}

// An object that no list and no get ever shows is missing all the same.
func TestNeverShown(t *testing.T) {
	m := build(t, row1())
	m.writes = append(m.writes, Write{pods, "web-9", "900", at(20), at(21), false})
	if got := verdicts(m.judge()); got != [steps]questions.Verdict{N, N, N} {
		t.Fatal(got)
	}
}

// An update of ours is under way while a round is asked: the answers may show it or not.
func TestAskedBeforeConfirmed(t *testing.T) {
	// Early in each step, so that the node still counts in it after our update.
	for step, second := range []float64{72, 462, 822} {
		s := row1()
		s.changes = append(s.changes, change{resource: pods, name: "keep", mark: "w7",
			asked: second - 0.05, effect: second + 1, confirmed: second + 1.5})
		m := build(t, s)
		m.planted[step] = second
		if got := m.judge().Steps[step].Confirmed; got.Verdict != Y {
			t.Errorf("step %d, the old one: %+v", step+1, m.judge().Steps)
		}
		version := versionOf(t, m, pods, "keep", second-0.05)
		for _, where := range []place{beforeList, oneGet, afterList} {
			m.tamper(t, step, where, pods, "keep", showAs("keep", version, "w1", "w7"))
		}
		if got := m.judge().Steps[step].Confirmed; got.Verdict != Y {
			t.Errorf("step %d, the new one: %+v", step+1, m.judge().Steps)
		}
	}
}
