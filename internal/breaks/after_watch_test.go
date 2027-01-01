package breaks

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"go.etcd.io/etcd/api/v3/mvccpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestAfterHidesTheFirstChangeAboveTheMarkOnly(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	s := b.NewStream()
	passes(t, s, updated(ghost, 3)) // no create of the mark has been seen
	arm(t, b)
	passes(t, s, updated(ghost, 7))
	passes(t, s, updated(ghost, markAt)) // "above", not "at or above"
	passes(t, s, created(mark, markAt), updated(keep, 11))
	in := encode(t, updated(keep, 11), updated(ghost, 12), updated(ghost, 13))
	gives(t, s, ms(1), in, Out{Bytes: encode(t, updated(keep, 11), updated(ghost, 13)), At: ms(1), Did: record.DidHid})
	passes(t, s, updated(ghost, 14))
	hides(t, b.NewStream(), updated(ghost, 12)) // the same change on another watch
}

// For every flag of watches: up to the mark all passes, and from there the flag does just what it
// does without -after. With and without -late.
func TestAfterLeavesEveryWatchFlagAsItWasFromTheMarkOn(t *testing.T) {
	for name, c := range map[string]struct {
		typ    string
		change func(rev int64) *mvccpb.Event
	}{
		record.FlagSkipChange:    {"UPDATE", func(r int64) *mvccpb.Event { return updated(ghost, r) }},
		record.FlagSwapChange:    {"UPDATE", func(r int64) *mvccpb.Event { return updated(ghost, r) }},
		record.FlagDoubleChange:  {"CREATE", func(r int64) *mvccpb.Event { return created(ghost, r) }},
		record.FlagEarlyProgress: {"CREATE", func(r int64) *mvccpb.Event { return created(ghost, r) }},
	} {
		for _, late := range []time.Duration{0, 2 * time.Second} {
			t.Run(name+" "+late.String(), func(t *testing.T) {
				b := marked(name, c.typ, late)
				before, after := b.NewStream(), New(Flag{Name: name, Type: c.typ, Key: ghost, Late: late}).NewStream()
				for _, rev := range []int64{3, 5, 7} {
					passes(t, before, c.change(rev))
					passes(t, after, updated(keep, rev)) // so that both count their responses alike
				}
				arm(t, b)
				same := func(events ...*mvccpb.Event) {
					t.Helper()
					in := encode(t, events...)
					want, err := after.Step(ms(2), in)
					if err != nil {
						t.Fatal(err)
					}
					gives(t, before, ms(2), in, want...)
				}
				same(c.change(11))
				same()
				same(c.change(12))
				same(updated(keep, 13))
				same(c.change(14))
			})
		}
	}
}

// Random orders of the two streams: the create of the mark and its answer on one, the changes on
// two watches. An update above the mark cannot be sent before the create left, and nothing else is
// fixed. Each watch must lose the first update above the mark and no other.
func TestAfterInRandomOrdersOfTheTwoStreams(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	for range 300 {
		afterInOneOrder(t, r, seed)
	}
}

func afterInOneOrder(t *testing.T, r *rand.Rand, seed uint64) {
	t.Helper()
	revisions := []int64{3, 5, 7, 11, 12, 13}
	var history [][]byte
	for _, rev := range revisions {
		history = append(history, encode(t, updated(ghost, rev)))
	}
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	sent := r.IntN(4) // before which change the create leaves: never after the first one above
	answered := sent + r.IntN(len(history)-sent+1)
	var feeds [2]chan []byte
	var hidden [2][]int64
	var done sync.WaitGroup
	for w := range feeds {
		feeds[w] = make(chan []byte, len(history))
		s := b.NewStream()
		done.Add(1)
		go func() {
			defer done.Done()
			i := 0
			for in := range feeds[w] {
				out, err := s.Step(ms(1), in)
				if err != nil {
					t.Error(err)
				}
				if len(out) == 0 {
					hidden[w] = append(hidden[w], revisions[i])
				}
				i++
			}
		}()
	}
	var create Call
	for i := 0; i <= len(history); i++ {
		if i == sent {
			create = sendMark(t, b)
		}
		if i == answered {
			answers(t, create, t0, acceptedAt(t, markAt), nil)
		}
		for _, w := range r.Perm(2) {
			if i < len(history) {
				feeds[w] <- history[i]
			}
		}
	}
	for _, feed := range feeds {
		close(feed)
	}
	done.Wait()
	for w, got := range hidden {
		if !slices.Equal(got, []int64{11}) {
			t.Errorf("seed %d, sent %d, answered %d: watch %d lost %v, want 11", seed, sent, answered, w, got)
		}
	}
}
