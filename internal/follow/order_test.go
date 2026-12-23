package follow

import (
	"maps"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// history makes random writes to a few names. It returns the watch events an honest
// server would send, and the state after each one.
func history(r *rand.Rand, writes int) (events []record.Watch, states []map[string]string) {
	state := map[string]string{}
	for version := 1; version <= writes; version++ {
		name := []string{"keep", "ghost", "third"}[r.IntN(3)]
		typ := record.TypeAdded
		if _, there := state[name]; there {
			typ = []string{record.TypeModified, record.TypeDeleted}[r.IntN(2)]
		}
		if typ == record.TypeDeleted {
			delete(state, name)
		} else {
			state[name] = strconv.Itoa(version)
		}
		events = append(events, event(typ, name, strconv.Itoa(version)))
		states = append(states, maps.Clone(state))
	}
	return events, states
}

func TestFollowsRandomHistories(t *testing.T) {
	const seed = 13
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	for run := range 500 {
		events, states := history(r, 30)
		f := New(nil, "0")
		for i, line := range events {
			if err := f.Apply(line); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(f.Copy(), states[i]) || f.At() != line.Version {
				t.Fatalf("seed %d run %d step %d: copy %v at %q, want %v", seed, run, i, f.Copy(), f.At(), states[i])
			}
		}
	}
}

// Late and doubled events and bookmarks, in many random orders, after a list from the middle of the
// history. Nothing is judged, so for each name the last change applied decides, and At is the version
// of the last line.
func TestAppliesEveryOrder(t *testing.T) {
	const seed = 39
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	for run := range 500 {
		events, states := history(r, 30)
		listed := r.IntN(len(states))
		var list record.Objects
		for name, version := range states[listed] {
			list = append(list, record.Object{Name: name, Version: version})
		}
		f, want := New(list, events[listed].Version), maps.Clone(states[listed])
		events = append(events, events...)
		for range 10 {
			events = append(events, event(record.TypeBookmark, "", strconv.Itoa(1+r.IntN(30))))
		}
		r.Shuffle(len(events), func(i, j int) { events[i], events[j] = events[j], events[i] })
		for i, line := range events {
			if err := f.Apply(line); err != nil {
				t.Fatal(err)
			}
			switch line.Type {
			case record.TypeAdded, record.TypeModified:
				want[line.Name] = line.Version
			case record.TypeDeleted:
				delete(want, line.Name)
			}
			if !maps.Equal(f.Copy(), want) || f.At() != line.Version {
				t.Fatalf("seed %d run %d step %d: copy %v at %q, want %v at %q",
					seed, run, i, f.Copy(), f.At(), want, line.Version)
			}
		}
	}
}

// The comparisons above are worth something only if a wrong copy differs from the state.
// So hide one delete, as minus will, and the copy must be wrong at the end.
func TestHiddenDeleteLeavesAWrongCopy(t *testing.T) {
	f := start()
	if err := f.Apply(event(record.TypeModified, "keep", "13")); err != nil {
		t.Fatal(err)
	}
	// ghost was deleted at 12, and the watch never said so: the truth is keep at 13 alone.
	want := map[string]string{"keep": "13", "ghost": "11"}
	if !maps.Equal(f.Copy(), want) || f.At() != "13" {
		t.Errorf("copy %v at %q, want the wrong copy %v at 13", f.Copy(), f.At(), want)
	}
}
