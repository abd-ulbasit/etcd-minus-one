package cluster

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// history is a run of a store that is always right, made up at random: writes of ours and of other
// programs, that overlap each other and the answers, some of them removals. Every write takes
// effect at some moment between being asked and being confirmed, and every answer reads the store
// at some moment of its own.
func history(r *rand.Rand) script {
	between := func(from, to float64) float64 { return from + r.Float64()*(to-from) }
	write := func(resource, name, mark string, asked float64) change {
		effect := between(asked, asked+1.5)
		return change{resource: resource, name: name, mark: mark, asked: asked, effect: effect,
			confirmed: between(effect, effect+1.5)}
	}
	s := script{number: 1, when: between, changes: []change{
		write(pods, "keep", "w1", 0.5), write(sets, "web", "w1", 3), write(pods, "web-0", "", 4)}}
	marks := 1
	for asked := between(8, 20); asked < 1090; asked += between(0.5, 12) {
		what := r.IntN(5)
		// We stop early, so that the node counts in every step.
		if what == 0 && asked > 180 {
			what = 1
		}
		switch what {
		case 0:
			marks++
			s.changes = append(s.changes, write(sets, "web", "w"+strconv.Itoa(marks), asked))
		case 1:
			s.changes = append(s.changes, write(sets, "web", "", asked))
		case 2:
			// Gone and made again. The two may overlap.
			gone := write(pods, "web-0", "", asked)
			gone.gone = true
			again := write(pods, "web-0", "", asked+between(0, 6))
			again.effect = max(again.effect, gone.effect+0.001)
			again.confirmed = max(again.confirmed, again.effect)
			s.changes = append(s.changes, gone, again)
		default:
			s.changes = append(s.changes, write(pods, "web-0", "", asked))
		}
	}
	return s
}

// old makes one get show its object as it was before a write that was confirmed before the get was
// asked. It returns the step of that get.
func old(r *rand.Rand, m *made, changes []change) int {
	type pick struct {
		round, get int
		was        record.Object
	}
	// The state just before each change took effect, worked out once.
	before := make([]map[id]record.Object, len(changes))
	for i, c := range changes {
		before[i] = stateAt(changes, c.effect-0.0000005)
	}
	var picks []pick
	for i, rd := range m.rounds {
		for j, get := range rd.Gets {
			key := id{get.Resource, get.Name}
			if !get.OK {
				continue
			}
			for k, c := range changes {
				if key != (id{c.resource, c.name}) || at(c.confirmed) >= get.Start {
					continue
				}
				// The object as it was before c, if it was there.
				if was, there := before[k][key]; there {
					picks = append(picks, pick{i, j, was})
				}
			}
		}
	}
	p := picks[r.IntN(len(picks))]
	get := &m.rounds[p.round].Gets[p.get]
	editGet(get, func(*record.Object) *record.Object { return &p.was })
	switch {
	case get.Start < at(400):
		return 0
	case get.Start < at(800):
		return 1
	}
	return 2
}

func TestManyOrders(t *testing.T) {
	const runs, first = 60, 20270101
	t.Logf("seeds %d to %d", first, first+runs-1)
	for seed := range uint64(runs) {
		r := rand.New(rand.NewPCG(first+seed, 0))
		s := history(r)
		m := build(t, s)
		if report := m.judge(); verdicts(report) != only(0, Y) {
			t.Fatalf("seed %d: a right store is judged %+v", first+seed, report.Steps)
		}
		step := old(r, m, numbered(slices.Clone(s.changes)))
		if got := m.judge().Steps[step].Confirmed; got.Verdict != N {
			t.Fatalf("seed %d: an old answer in step %d is judged %+v", first+seed, step+1, got)
		}
	}
}
