package questions

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// history makes up a run in which nothing is wrong: every write takes effect at some moment
// between its start and its end, every answer reads at some moment between its own, and the watch
// gets each change within 25 seconds, in order.
type history struct {
	r        *rand.Rand
	lines    []record.ObservationLine
	moments  []float64 // when each change took effect
	states   []state   // the state from that moment on
	now      state
	revision int
	round    int
	seen     float64 // when the watch got its last change
}

func (h *history) between(from, to float64) float64 { return from + h.r.Float64()*(to-from) }

func (h *history) write(watch int, op, name string, from float64) float64 {
	to := from + h.between(0.01, 2)
	effect := h.between(from, to)
	h.revision++
	version, typ := strconv.Itoa(h.revision), record.TypeAdded
	switch op {
	case record.OpUpdate:
		typ = record.TypeModified
	case record.OpDelete:
		typ = record.TypeDeleted
	}
	shown := version
	if op == record.OpDelete {
		shown = ""
	}
	if name == "keep" {
		h.now.keep = shown
	} else {
		h.now.ghost = shown
	}
	h.moments, h.states = append(h.moments, effect), append(h.states, h.now)
	h.lines = append(h.lines, write(op, name, shown, from, to))
	if watch != 0 {
		h.seen = max(h.seen+0.001, effect+h.between(0, 20))
		h.lines = append(h.lines, event(watch, typ, name, version, h.seen))
	}
	return to
}

func (h *history) stateAt(t float64) state {
	i, _ := slices.BinarySearch(h.moments, t)
	if i == 0 {
		return state{}
	}
	return h.states[i-1]
}

func (h *history) rounds(from, to float64) float64 {
	for from < to {
		h.round++
		for i, line := range roundAt(h.round, from, state{}) {
			a := line.(record.Answer)
			s := h.stateAt(from + 0.1*float64(i) + h.between(0.001, 0.099))
			switch a.Name {
			case "keep":
				a.Objects = get("keep", s.keep)
			case "ghost":
				a.Objects = get("ghost", s.ghost)
			default:
				a.Objects = s.list()
			}
			h.lines = append(h.lines, a)
		}
		from += h.between(0.4, 12)
	}
	return from
}

// random makes the writes first, so that an answer can read any of them. It returns a draft, and
// when the second client opens and closes, see finish.
func random(r *rand.Rand) (draft record.Observation, opens, closes float64) {
	h := &history{r: r, revision: 3}
	t := h.write(0, record.OpCreate, "keep", 1)
	t = h.write(0, record.OpCreate, "ghost", t+h.between(0, 3))
	opened := t + 0.5
	h.lines = append(h.lines, open(1, strconv.Itoa(h.revision), opened, h.now))
	writes := []float64{}
	for t = opened + 0.5; r.IntN(3) == 0; t += h.between(0, 40) {
		t = h.write(1, record.OpUpdate, "keep", t)
		writes = append(writes, t)
	}
	quietBefore := t + 30
	t = h.write(1, record.OpDelete, "ghost", quietBefore+h.between(12, 30))
	deleted := t
	next := t + h.between(0, 1)
	t = h.write(1, record.OpUpdate, "keep", next)
	for r.IntN(3) == 0 {
		t = h.write(1, record.OpUpdate, "keep", t+h.between(0, 40))
	}
	restart := t + h.between(70, 120)
	h.rounds(opened+0.5, deleted-3)
	h.rounds(max(deleted, h.lastRound()+0.5), restart-0.5)
	ready := restart + h.between(1, 60)
	h.lines = append(h.lines, record.Restart{Start: at(restart), Ready: at(ready)},
		event(1, record.TypeClosed, "", "", restart+0.2),
		open(2, strconv.Itoa(h.revision), ready+0.5, h.now))
	end := h.rounds(ready+1, ready+h.between(5, 60))
	h.lines = append(h.lines, event(2, record.TypeClosed, "", "", end+1))
	draft = record.Observation{Run: record.Run{ID: "r", Part: record.PartB, Commit: "c"}, Lines: h.lines}
	// The second client opens between the delete and the next update of keep, and the restart ends it.
	return draft, (deleted + next) / 2, restart + 0.3
}

func (h *history) lastRound() float64 {
	a := h.lines[len(h.lines)-1].(record.Answer)
	return float64(a.End-at(0)) / 1e6
}

// lineWhere picks one line of type L at random and returns its index.
func lineWhere[L record.ObservationLine](r *rand.Rand, o record.Observation, pick func(L) bool) int {
	var found []int
	for i, line := range o.Lines {
		if l, ok := line.(L); ok && pick(l) {
			found = append(found, i)
		}
	}
	return found[r.IntN(len(found))]
}

// Each break makes one edit and says which question it must not leave at yes.
var breaks = map[string]func(r *rand.Rand, o *record.Observation) (question int){
	"an answer shows a version nobody wrote": func(r *rand.Rand, o *record.Observation) int {
		i := lineWhere(r, *o, func(a record.Answer) bool { return a.Name == "keep" })
		a := o.Lines[i].(record.Answer)
		a.Objects = get("keep", "999")
		o.Lines[i] = a
		return 0
	},
	"a list after the restart loses keep": func(r *rand.Rand, o *record.Observation) int {
		i := lineWhere(r, *o, func(a record.Answer) bool { return a.How == record.HowList && a.Start > restartOf(*o) })
		a := o.Lines[i].(record.Answer)
		a.Objects = state{}.list()
		o.Lines[i] = a
		return 1
	},
	"the watch misses a change": func(r *rand.Rand, o *record.Observation) int {
		i := lineWhere(r, *o, ourEvent)
		o.Lines = slices.Delete(o.Lines, i, i+1)
		return 2
	},
	"the watch gets a change twice": func(r *rand.Rand, o *record.Observation) int {
		i := lineWhere(r, *o, ourEvent)
		o.Lines = slices.Insert(o.Lines, i, o.Lines[i])
		return 2
	},
	"a request failed": func(r *rand.Rand, o *record.Observation) int {
		i := lineWhere(r, *o, func(record.Answer) bool { return true })
		a := o.Lines[i].(record.Answer)
		failAnswer(&a)
		o.Lines[i] = a
		return r.IntN(3)
	},
}

func ourEvent(w record.Watch) bool {
	return w.Type != record.TypeOpen && (w.Name == "keep" || w.Name == "ghost")
}

func restartOf(o record.Observation) int64 {
	for _, line := range o.Lines {
		if restart, ok := line.(record.Restart); ok {
			return restart.Start
		}
	}
	panic("no restart")
}

func TestRandomHistories(t *testing.T) {
	const seed = 18
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, seed))
	for number := range 500 {
		draft, opens, closes := random(r)
		if report := Judge(finish(draft, opens, closes)); judged(report) != allYes || report.Healed != (Healed{}) {
			t.Fatalf("seed %d, history %d: %+v", seed, number, report)
		}
		for name, edit := range breaks {
			broken := record.Observation{Run: draft.Run, Lines: slices.Clone(draft.Lines)}
			// Each edit has its own generator, so the order of the map does not change the histories.
			question := edit(rand.New(rand.NewPCG(seed, uint64(number))), &broken)
			if report := Judge(finish(broken, opens, closes)); judged(report)[question] == Yes {
				t.Fatalf("seed %d, history %d, %s: question %d is yes: %+v", seed, number, name, question+1, report)
			}
		}
	}
}
