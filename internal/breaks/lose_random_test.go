package breaks

import (
	"math/rand"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"
)

// lossy is one random order: etcd's history, the client's create and the delete of minus, and
// watches that are sent the history, each from a place of its own, in pieces of any size.
type lossy struct {
	b        *Break
	history  []*mvccpb.Event
	created  int // the index of the create in history
	stage    int // 0 nothing, 1 create on its way, 2 etcd created, 3 minus told, 4 etcd deleted, 5 minus told
	create   Call
	delete   Ask
	watches  []*lossyWatch
	waited   int
	unharmed int // responses without the key that left while others waited
}

type lossyWatch struct {
	stream *Stream
	next   int // the index in history it is sent next
	done   chan []*mvccpb.Event
	want   []*mvccpb.Event // of the response that waits
}

// there is how much of the history etcd has made by now.
func (l *lossy) there() int {
	switch {
	case l.stage < 2:
		return l.created
	case l.stage < 4:
		return l.created + 2 // etcd may have written another key behind the create
	}
	return len(l.history)
}

func (l *lossy) client(t *testing.T) {
	switch l.stage {
	case 0:
		l.create = l.b.Call(methodTxn)
		asks(t, l.create, time.Now(), update(t, 0))
	case 2:
		l.delete = ownDelete(t, answers(t, l.create, time.Now(), acceptedAt(t, l.revision(l.created)), nil))
	case 4:
		if err := l.delete.Check(removedAt(t, l.revision(l.created+2), 1, l.revision(l.created)), nil); err != nil {
			t.Fatal(err)
		}
	}
	l.stage++
}

func (l *lossy) revision(i int) int64 { return l.history[i].Kv.ModRevision }

// send gives one watch its next piece of history and wants it to wait exactly when the piece has
// the key and the two revisions are not both known.
func (l *lossy) send(t *testing.T, r *rand.Rand, w *lossyWatch) {
	if w.done != nil || w.next >= l.there() {
		return
	}
	piece := l.history[w.next : w.next+1+r.Intn(l.there()-w.next)]
	w.next += len(piece)
	hasKey := false
	w.want = nil
	for i, e := range piece {
		ours := w.next-len(piece)+i == l.created || w.next-len(piece)+i == l.created+2
		hasKey = hasKey || string(e.Kv.Key) == ghost
		if !ours {
			w.want = append(w.want, e)
		}
	}
	done, data := make(chan []*mvccpb.Event, 1), encode(t, piece...)
	w.done = done
	go func() {
		out, err := w.stream.Step(time.Now(), data)
		var got pb.WatchResponse
		if err == nil && len(out) == 1 {
			err = proto.Unmarshal(out[0].Bytes, &got)
		}
		if err != nil || len(out) > 1 {
			t.Errorf("%v: %v", out, err)
		}
		done <- got.Events
	}()
	synctest.Wait()
	mustWait := hasKey && l.stage > 0 && l.stage < 5
	if waits := len(done) == 0; waits != mustWait {
		t.Errorf("stage %d, key in the response %v: waits %v", l.stage, hasKey, waits)
	}
	if mustWait {
		l.waited++
		return
	}
	if l.stage > 0 && l.stage < 5 {
		l.unharmed++
	}
	l.collect(t, w)
}

func (l *lossy) collect(t *testing.T, w *lossyWatch) {
	if w.done == nil || len(w.done) == 0 {
		return
	}
	got := <-w.done
	w.done = nil
	// Before the create is on its way it cannot be in a piece, so what is hidden is always the same.
	if !slices.EqualFunc(got, w.want, func(a, b *mvccpb.Event) bool { return a.Type == b.Type && a.Kv.ModRevision == b.Kv.ModRevision }) {
		t.Errorf("sent %v, want %v", got, w.want)
	}
}

// history is updates of keep, with older changes of the key in front, the create, one update of
// keep, the delete, and later changes.
func lossyHistory(r *rand.Rand) (history []*mvccpb.Event, create int) {
	rev := int64(1)
	add := func(e func(string, int64) *mvccpb.Event, key string) {
		rev++
		history = append(history, e(key, rev))
	}
	for range r.Intn(3) {
		add(created, ghost)
		add(deleted, ghost)
	}
	for range r.Intn(3) {
		add(updated, keep)
	}
	create = len(history)
	add(created, ghost)
	add(updated, keep)
	add(deleted, ghost)
	for range r.Intn(4) {
		add(updated, keep)
		add(created, ghost)
	}
	return history, create
}

func (l *lossy) run(t *testing.T, r *rand.Rand) {
	for l.stage < 5 || slices.ContainsFunc(l.watches, func(w *lossyWatch) bool {
		return w.done != nil || w.next < len(l.history)
	}) {
		switch n := r.Intn(10); {
		case n == 0 && l.stage < 5:
			l.client(t)
			synctest.Wait()
		case n == 1 && len(l.watches) < 6:
			l.watches = append(l.watches, &lossyWatch{stream: l.b.NewStream(), next: r.Intn(l.there() + 1)})
		default:
			w := l.watches[r.Intn(len(l.watches))]
			l.send(t, r, w)
		}
		for _, w := range l.watches {
			l.collect(t, w)
			// Once both are known nothing waits. Without this a response that stays would be
			// waited for in a loop that never blocks, so the clock of the limit would never move.
			if l.stage == 5 && w.done != nil {
				t.Errorf("a response still waits after both revisions are known")
			}
		}
		if t.Failed() {
			return
		}
	}
}

func TestRandomOrdersOfAnswerAndWatch(t *testing.T) {
	seed := *seedFlag
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	t.Logf("seed %d; repeat with -args -seed=%d", seed, seed)
	r := rand.New(rand.NewSource(seed))
	waited, unharmed := 0, 0
	for i := 0; i < 500 && !t.Failed(); i++ {
		synctest.Test(t, func(t *testing.T) {
			history, create := lossyHistory(r)
			l := &lossy{b: losing(0), history: history, created: create}
			for range 1 + r.Intn(3) {
				l.watches = append(l.watches, &lossyWatch{stream: l.b.NewStream()})
			}
			l.run(t, r)
			waited, unharmed = waited+l.waited, unharmed+l.unharmed
		})
	}
	// Orders in which nothing waits, or nothing passes meanwhile, would pass while testing nothing.
	if waited < 200 || unharmed < 100 {
		t.Errorf("seed %d: %d responses waited, %d passed meanwhile", seed, waited, unharmed)
	}
}

// FuzzLoseStep gives the watches of -lose-write any bytes once both revisions are known. What
// leaves must be what came in without the two changes of the key, and nothing else.
func FuzzLoseStep(f *testing.F) {
	f.Add(encode(f, created(ghost, 4), updated(keep, 4), deleted(ghost, 5), created(ghost, 9)))
	f.Add([]byte{0x38, 0x01})
	f.Add([]byte{0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		b := losing(0)
		lost(t, b)
		out, err := b.NewStream().Step(t0, data)
		if err != nil {
			return
		}
		var in, got pb.WatchResponse
		if err := proto.Unmarshal(data, &in); err != nil {
			t.Fatalf("accepted what cannot be decoded: %v", err)
		}
		var want []*mvccpb.Event
		for _, e := range in.Events {
			revision := e.GetKv().GetModRevision()
			if string(e.GetKv().GetKey()) != ghost || revision != 4 && revision != 5 {
				want = append(want, e)
			}
		}
		if len(out) == 0 {
			if len(want) != 0 || len(in.Events) == 0 {
				t.Fatalf("dropped a response with %d events, %d to keep", len(in.Events), len(want))
			}
			return
		}
		if err := proto.Unmarshal(out[0].Bytes, &got); err != nil {
			t.Fatalf("sent what cannot be decoded: %v", err)
		}
		if !slices.EqualFunc(got.Events, want, func(a, b *mvccpb.Event) bool { return proto.Equal(a, b) }) {
			t.Fatalf("sent %v, want %v", got.Events, want)
		}
	})
}
