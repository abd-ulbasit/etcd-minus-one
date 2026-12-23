package breaks

import (
	"bytes"
	"flag"
	"math/rand"
	"sync"
	"testing"
	"time"

	"go.etcd.io/etcd/api/v3/mvccpb"
)

var seedFlag = flag.Int64("seed", 0, "seed for the random orders; 0 takes the clock")

// history is etcd's side: one transaction per revision, each with one to three keys.
func history(r *rand.Rand) []*mvccpb.Event {
	keys := []string{ghost, ghost + "-2", "/registry/configmaps/default/keep", "k"}
	var all []*mvccpb.Event
	for rev := int64(1); rev <= 30; rev++ {
		for _, i := range r.Perm(len(keys))[:1+r.Intn(3)] {
			typ := mvccpb.Event_PUT
			if r.Intn(2) == 0 {
				typ = mvccpb.Event_DELETE
			}
			all = append(all, event(typ, keys[i], rev))
		}
	}
	return all
}

// model is the simple answer: the input without the one change, and when it may leave.
type model struct {
	late  time.Duration
	rev   int64 // 0 until the change was seen
	first time.Time
}

func (m *model) isChange(e *mvccpb.Event) bool {
	return m.rev != 0 && string(e.Kv.Key) == ghost && e.Kv.ModRevision == m.rev
}

func (m *model) want(t *testing.T, now, previous time.Time, events []*mvccpb.Event) (Out, bool) {
	has := false
	var kept []*mvccpb.Event
	for _, e := range events {
		if m.rev == 0 && e.Type == mvccpb.Event_DELETE && string(e.Kv.Key) == ghost {
			m.rev, m.first = e.Kv.ModRevision, now
		}
		if m.isChange(e) {
			has = true
		}
		if !m.isChange(e) || m.late > 0 {
			kept = append(kept, e)
		}
	}
	want := Out{Bytes: encode(t, kept...), At: now}
	if previous.After(want.At) {
		want.At = previous
	}
	if has && m.late == 0 {
		want.Did = "hid"
	}
	if due := m.first.Add(m.late); has && m.late > 0 && due.After(now) {
		want.Did = "held"
		if due.After(want.At) {
			want.At = due
		}
	}
	return want, len(kept) > 0 || len(events) == 0
}

type watch struct {
	stream *Stream
	next   int       // index into the history
	at     time.Time // when its last message left
}

// round feeds many watches the same history in random pieces and order, with reconnects.
func round(t *testing.T, r *rand.Rand, late time.Duration) (changed int) {
	all := history(r)
	b, m, now := newBreak(late), &model{late: late}, t0
	watches := make([]watch, 1+r.Intn(5))
	for i := range watches {
		watches[i] = watch{stream: b.NewStream(), next: r.Intn(len(all))}
	}
	for n := 0; n < 100; n++ {
		now = now.Add(time.Duration(r.Intn(500)) * time.Millisecond)
		w := &watches[r.Intn(len(watches))]
		if r.Intn(10) == 0 || w.next == len(all) {
			*w = watch{stream: b.NewStream(), next: r.Intn(len(all))}
		}
		size := r.Intn(min(6, len(all)-w.next+1)) // 0 is a progress message
		events := all[w.next : w.next+size]
		w.next += size
		want, sent := m.want(t, now, w.at, events)
		got, err := w.stream.Step(now, encode(t, events...))
		if err != nil {
			t.Fatal(err)
		}
		if !sent {
			if len(got) != 0 {
				t.Fatalf("step %d: sent a response that had only the hidden change", n)
			}
			changed++
			continue
		}
		if len(got) != 1 || !bytes.Equal(got[0].Bytes, want.Bytes) || !got[0].At.Equal(want.At) || got[0].Did != want.Did {
			t.Fatalf("step %d, late %v:\n got %+v\nwant %+v", n, late, got, want)
		}
		w.at = want.At
		if want.Did != "" {
			changed++
		}
	}
	return changed
}

func TestRandomOrders(t *testing.T) {
	seed := *seedFlag
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	t.Logf("seed %d; repeat with -args -seed=%d", seed, seed)
	r := rand.New(rand.NewSource(seed))
	hidden, held := 0, 0
	for i := 0; i < 2000 && !t.Failed(); i++ {
		if i%2 == 0 {
			hidden += round(t, r, 0)
		} else {
			held += round(t, r, time.Duration(1+r.Intn(3000))*time.Millisecond)
		}
	}
	// Rounds that never meet the change would pass while testing nothing.
	if hidden < 1000 || held < 1000 {
		t.Errorf("seed %d: the change was hidden %d times and held %d times", seed, hidden, held)
	}
}

// Streams run on their own goroutines in minus. Every stream here gets a delete of another
// revision, so two streams that each pick for themselves do not agree. It takes many new
// breaks, because only the pick at the start writes to what all streams share. Run it with
// -race too: a missing lock does not always change an answer.
func TestStreamsAtTheSameTime(t *testing.T) {
	var in [8][]byte
	for i := range in {
		in[i] = encode(t, del(int64(i+1)), put("k", 100))
	}
	for _, late := range []time.Duration{0, time.Second} {
		for range 1000 {
			b, start := newBreak(late), make(chan struct{})
			var out [len(in)][]Out
			var wg sync.WaitGroup
			for i := range in {
				wg.Go(func() {
					s := b.NewStream()
					<-start
					var err error
					if out[i], err = s.Step(t0, in[i]); err != nil {
						t.Error(err)
					}
				})
			}
			close(start)
			wg.Wait()
			picked := 0
			for i, o := range out {
				if len(o) != 1 {
					t.Fatalf("late %v, stream %d: got %d messages", late, i, len(o))
				}
				if o[0].Did != "" {
					picked++
				} else if !bytes.Equal(o[0].Bytes, in[i]) {
					t.Fatalf("late %v, stream %d: changed a response the flag did not claim", late, i)
				}
			}
			if picked != 1 {
				t.Fatalf("late %v: %d revisions picked, want one", late, picked)
			}
		}
	}
}

// The order of a stream is kept under the same mutex as the pick. This is for the race
// detector: without -race, nothing here is likely to fail.
func TestOneStreamFromManyGoroutines(t *testing.T) {
	in := encode(t, del(5))
	for _, late := range []time.Duration{0, time.Second} {
		s := newBreak(late).NewStream()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if _, err := s.Step(t0, in); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
}
