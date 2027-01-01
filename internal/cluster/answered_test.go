package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// lateInTheLog makes the write at the index one that our client knew of long before the audit log
// did. In a real run it is microseconds, here it is long enough for a round to fall in between.
func lateInTheLog(m *made, i int, confirmed float64) {
	m.writes[i].Confirmed = at(confirmed)
}

// writeAt is the index of the write of an object that was asked at a second.
func writeAt(t *testing.T, m *made, resource, name string, asked float64) int {
	t.Helper()
	i := slices.IndexFunc(m.writes, func(w Write) bool {
		return w.Resource == resource && w.Name == name && w.Asked == at(asked)
	})
	if i < 0 {
		t.Fatalf("no write of %s %s at %v", resource, name, asked)
	}
	return i
}

// Our client has the answer to a create before the time that the audit log gives it. From then on
// the object must be there.
func TestAnsweredBeforeTheLogSaysSo(t *testing.T) {
	late := func() *made {
		m := build(t, row4())
		lateInTheLog(m, writeAt(t, m, pods, "reader", 5), 9)
		return m
	}
	if got := verdicts(late().judge()); got != only(0, Y) {
		t.Fatalf("a good run: %v", got)
	}
	m := late()
	editPods(&m.roundAt(7).Before.Pods.Items, "reader", gone)
	if got := m.judge(); verdicts(got) != only(0, N) {
		t.Errorf("a list after our answer lacks the Pod: %+v", got.Steps)
	}
	// The log is the earlier one: then its time counts, as for any other write.
	m = build(t, row4())
	i := slices.IndexFunc(m.requests, func(q record.Request) bool { return q.Name == "reader" })
	m.requests[i].End = at(9)
	editPods(&m.roundAt(7).Before.Pods.Items, "reader", gone)
	if got := m.judge(); verdicts(got) != only(0, N) {
		t.Errorf("a list after the log's answer lacks the Pod: %+v", got.Steps)
	}
}

// In row 7 a number can come twice for one object. Our answer is of the write that was asked
// during our request, not of the other one.
func TestAnswerOfTheRightWrite(t *testing.T) {
	m := build(t, row7())
	second := writeAt(t, m, cms, "count", 24)
	other := m.writes[second]
	other.Asked, other.Confirmed = at(60), at(61)
	m.writes = append([]Write{other}, m.writes...)
	r, err := readRun(m.cluster(), m.writes, m.row)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range r.history[id{cms, "count"}] {
		if w.Confirmed < w.Asked {
			t.Errorf("confirmed before it was asked: %+v", w.Write)
		}
	}
}

// A write with our number that was not asked during our request is not ours. The edges count as
// during: the clock has microseconds.
func TestOurWriteIsInTheList(t *testing.T) {
	cases := []struct {
		name  string
		asked int64
		found bool
	}{
		{"before", at(5) - 1, false},
		{"as we asked", at(5), true},
		{"as we were answered", at(5.2), true},
		{"after", at(5.2) + 1, false},
	}
	for _, c := range cases {
		m := build(t, row4())
		i := writeAt(t, m, pods, "reader", 5)
		m.writes[i].Asked, m.writes[i].Confirmed = c.asked, at(5.3)
		_, err := readRunOf(m)
		if found := err == nil; found != c.found {
			t.Errorf("%s: %v", c.name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "not in the list of writes") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// The pairs are judged after all rounds. A wrong one does not hide a later wrong round.
func TestWrongPairThenWrongRound(t *testing.T) {
	m := build(t, row7())
	m.tamper(t, 1, pairGet, pods, "keep", gone)
	editPods(&m.roundAt(397).After.Pods.Items, "keep", gone)
	if got := m.judge().Steps[0].RightFrom; got != 0 {
		t.Errorf("right from %d, and the last round of the step is wrong", got)
	}
}

// A pair is one round: its right get does not make up for its wrong list.
func TestPairIsOneRound(t *testing.T) {
	m := build(t, row7())
	m.tamper(t, 1, pairList, pods, "keep", gone)
	if got := m.judge().Steps[0].RightFrom; got != at(52) {
		t.Errorf("right from %d, want %d", got, at(52))
	}
}

// Somebody else removes our object while an answer is under way: what it must show is not known.
func TestRemovedByOthersDuringAnAnswer(t *testing.T) {
	key := id{pods, "a"}
	r := &run{history: map[id][]written{}, ours: map[id][]record.Write{key: {
		{Op: record.OpCreate, Name: "a", Mark: "w1", Start: 1, End: 20, Version: "9"}}}}
	if err := r.addWrites([]Write{writeOf("9", 10, 20, false), writeOf("10", 150, 300, true)}); err != nil {
		t.Fatal(err)
	}
	shown := record.Object{Name: "a", Version: "9", Marks: []string{"w1"}}
	for end, want := range map[int64]verdict{150: Y, 151: C} {
		if got := r.judgeObject(key, 100, end, &shown); got.Verdict != want {
			t.Errorf("answered at %d: %+v, want %v", end, got, want)
		}
	}
}
