package cluster

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// lastRound is when the last round of a made up run ends.
const lastRound = 1197.9

// late adds a request of ours that was sent at the microsecond start and touches no round: the
// rounds are made already.
func late(m *made, op, resource, name string, start int64) {
	version := strconv.Itoa(1_000_000 + len(m.writes))
	m.writes = append(m.writes, Write{resource, name, version, start, start + 200_000, op == record.OpDelete})
	m.requests = append(m.requests, record.Request{Start: start, End: start + 200_000, Who: "one",
		Op: op, Resource: resource, Name: name, Mark: "w1", OK: true, Version: version})
}

func end(m *made, start int64) { late(m, record.OpCreate, cms, "end", start) }

// endLast is the file of a run in the order of a real one: the create of end is its last line.
func endLast(m *made) record.Cluster {
	c := m.cluster()
	i := slices.IndexFunc(c.Lines, func(line record.ClusterLine) bool {
		q, ok := line.(record.Request)
		return ok && q.Name == "end"
	})
	line := c.Lines[i]
	c.Lines = append(slices.Delete(c.Lines, i, i+1), line)
	return c
}

// unchanged wants the same report, every field of it, with the create of end as without, wherever
// its line stands.
func unchanged(t *testing.T, name string, m *made) {
	t.Helper()
	want := m.judge()
	end(m, at(1200))
	if got := m.judge(); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: with end %+v, without %+v", name, got.Steps, want.Steps)
	}
	if got := Judge(endLast(m), m.writes, m.row); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: with end as the last line %+v, without %+v", name, got.Steps, want.Steps)
	}
}

func TestTheEndChangesNoAnswer(t *testing.T) {
	for name, s := range all() {
		unchanged(t, name, build(t, s()))
		// A run with an answer that is wrong, and one with a step that cannot be judged.
		wrong := build(t, s())
		wrong.rounds[200].Gets[0].Object, wrong.rounds[200].Gets[0].Pod = nil, nil
		*wrong.rounds[200].Gets[0].Found = false
		unchanged(t, name+", a wrong answer", wrong)
		hole := build(t, s())
		hole.rounds = hole.rounds[:150]
		unchanged(t, name+", a hole", hole)
	}
	const runs, first = 40, 20270103
	t.Logf("seeds %d to %d", first, first+runs-1)
	for seed := range uint64(runs) {
		r := rand.New(rand.NewPCG(first+seed, 0))
		s := history(r)
		m := build(t, s)
		if seed%2 == 1 {
			old(r, m, numbered(slices.Clone(s.changes)))
		}
		unchanged(t, "seed "+strconv.FormatUint(first+seed, 10), m)
	}
}

// Each of these is a request like any other. It is the last one then, and no round comes after it.
func TestWhatCountsAsARequest(t *testing.T) {
	over, none := at(lastRound), [steps]verdict{C, C, C}
	for name, add := range map[string]func(*made){
		"end during the last round":  func(m *made) { end(m, at(lastRound-0.4)) },
		"end as the last round ends": func(m *made) { end(m, over) },
		"end before the last round":  func(m *made) { end(m, at(1190)) },
		"a second end":               func(m *made) { end(m, over+1); end(m, at(1300)) },
		"a second end, same time":    func(m *made) { end(m, at(1200)); end(m, at(1200)) },
		"another request after end":  func(m *made) { end(m, at(1200)); late(m, record.OpCreate, cms, "more", at(1201)) },
		"a delete of end":            func(m *made) { late(m, record.OpDelete, cms, "end", at(1200)) },
		"an update of end":           func(m *made) { late(m, record.OpUpdate, cms, "end", at(1200)) },
		"another kind of that name":  func(m *made) { late(m, record.OpCreate, sets, "end", at(1200)) },
		"another ConfigMap":          func(m *made) { late(m, record.OpCreate, cms, "end2", at(1200)) },
	} {
		m := build(t, row4())
		add(m)
		if got := verdicts(m.judge()); got != none {
			t.Errorf("%s: %q", name, got)
		}
		// The order of the lines does not say which request is which.
		slices.Reverse(m.requests)
		if got := verdicts(m.judge()); got != none {
			t.Errorf("%s, the other way round: %q", name, got)
		}
	}
	m := build(t, row4())
	end(m, over+1)
	if got := verdicts(m.judge()); got != only(0, Y) {
		t.Errorf("a microsecond after the last round: %q", got)
	}
}

// Only the time of the last request leaves end out. Every other rule holds for it.
func TestTheEndIsStillARequest(t *testing.T) {
	m := build(t, row4())
	end(m, at(1200))
	m.writes = m.writes[:len(m.writes)-1]
	if got := m.judge(); got.Steps[0].Confirmed.Verdict != C {
		t.Errorf("end without a write: %+v", got.Steps[0])
	}
	// One that failed has no version and no write.
	m = build(t, row4())
	end(m, at(1200))
	m.writes = m.writes[:len(m.writes)-1]
	q := &m.requests[len(m.requests)-1]
	q.OK, q.Error, q.Version = false, "refused", ""
	wantHoles(t, "end failed", m, fromThenOn(0, "of configmaps end failed")...)
}

func TestWhichLineIsTheEnd(t *testing.T) {
	round := record.Round{Start: 10, End: 20}
	create := func(start int64) record.Request {
		return record.Request{Start: start, Op: record.OpCreate, Resource: cms, Name: "end"}
	}
	for name, c := range map[string]struct {
		lines []record.ClusterLine
		want  int
	}{
		"nothing":                   {nil, -1},
		"after the round":           {[]record.ClusterLine{create(21), round}, 0},
		"the first of two":          {[]record.ClusterLine{round, create(30), create(40)}, 1},
		"the first of two, on top":  {[]record.ClusterLine{create(30), round, create(40)}, 0},
		"the first is written last": {[]record.ClusterLine{create(40), round, create(30)}, 2},
		"two at the same time":      {[]record.ClusterLine{round, create(30), create(30)}, 1},
		"before the latest round":   {[]record.ClusterLine{create(25), record.Round{Start: 30, End: 40}, round}, -1},
		"one before and one after":  {[]record.ClusterLine{round, create(5), create(30)}, 2},
	} {
		if got := EndWrite(c.lines); got != c.want {
			t.Errorf("%s: line %d, want %d", name, got, c.want)
		}
	}
}
