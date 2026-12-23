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

// The comparison above is worth something only if a wrong copy differs from the state.
// So hide one delete, as minus will, and the copy must be wrong at the end.
func TestHiddenDeleteLeavesAWrongCopy(t *testing.T) {
	f := start()
	if err := f.Apply(event(record.TypeModified, "keep", "13")); err != nil {
		t.Fatal(err)
	}
	truth := map[string]string{"keep": "13"} // ghost was deleted at 12, and the watch never said so
	if maps.Equal(f.Copy(), truth) {
		t.Errorf("copy %v equals the truth, though the delete of ghost was never applied", f.Copy())
	}
}
