package breaks

import (
	"bytes"
	"cmp"
	"math/rand"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// rowHistory is etcd's side: a create of ghost, updates, and other keys, one change a revision.
// It ends with an update, so that every change of ghost but the last has a next one.
func rowHistory(r *rand.Rand) []*mvccpb.Event {
	all := []*mvccpb.Event{put(keep, 1), created(ghost, 2)}
	for rev := int64(3); rev < 20; rev++ {
		if r.Intn(3) == 0 {
			all = append(all, updated(ghost, rev))
		} else {
			all = append(all, put(keep, rev))
		}
	}
	return append(all, updated(ghost, 20), updated(ghost, 21))
}

// sim is one stream: what it was given, and what Step said, in the order it said it.
type sim struct {
	step  *Stream
	in    [][]byte
	out   []Out
	next  map[int64]int // how far each watch has read the history
	given []time.Time
	falls map[int64]fall // how each watch was sent the two changes of row 2
	ended bool           // Step refused to go on, as it has to
}

// fall is how etcd's responses to a watch fall around the change and the next one of row 2.
type fall struct {
	at           int  // the change is this event of its response
	one, refused bool // both are in one response; moving them would move other events
}

func (s *sim) feed(t *testing.T, now time.Time, response []byte) {
	t.Helper()
	if s.ended {
		return
	}
	s.in, s.given = append(s.in, response), append(s.given, now)
	outs, err := s.step.Step(now, response)
	watch, _ := revisions(t, response)
	if s.ended = s.falls[watch].refused; s.ended != (err != nil) {
		t.Fatalf("watch %d fell %+v, and Step said %v", watch, s.falls[watch], err)
	}
	for _, o := range outs {
		if o.Keep {
			continue
		}
		o.Pos = cmp.Or(o.Pos, len(s.in))
		s.out = append(s.out, o)
	}
}

// send gives the watch its next size changes. Size 0 is progress.
func (s *sim) send(t *testing.T, now time.Time, all []*mvccpb.Event, watch int64, size int) {
	t.Helper()
	at := s.next[watch]
	size = min(size, len(all)-at)
	s.next[watch] = at + size
	if s.falls != nil {
		s.falls[watch] = fallOf(all, at, at+size, s.falls[watch])
	}
	s.feed(t, now, encodeFor(t, watch, all[at:at+size]...))
}

// fallOf says what the response with all[from:to] adds to what is known of a watch.
func fallOf(all []*mvccpb.Event, from, to int, c fall) fall {
	_, change, next := wantSwapped(all)
	i, j := int(change)-1, int(next)-1 // the history has one change a revision, from 1 on
	hasChange, hasNext := from <= i && i < to, from <= j && j < to
	if hasChange {
		c.at, c.one = i-from, hasNext
	}
	if hasNext && !c.one {
		c.refused = c.at > 0 || to-from > 1
	}
	return c
}

// delivered is the order the client gets it in: the earliest At first, else as Step said.
func (s *sim) delivered() []Out {
	sorted := slices.Clone(s.out)
	slices.SortStableFunc(sorted, func(a, b Out) int { return a.At.Compare(b.At) })
	return sorted
}

func revisions(t *testing.T, data []byte) (watch int64, revs []int64) {
	t.Helper()
	var r pb.WatchResponse
	if err := proto.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Events {
		revs = append(revs, e.Kv.ModRevision)
	}
	return r.WatchId, revs
}

// streams feeds some streams with some watches each in a random order, then reads every
// watch to the end, so that nothing has a reason to wait any more.
func streams(t *testing.T, r *rand.Rand, b *Break, all []*mvccpb.Event, size int) []*sim {
	now := t0
	newSim := func(next map[int64]int) *sim {
		s := &sim{step: b.NewStream(), next: next}
		if b.flag.Name == record.FlagSwapChange {
			s.falls = map[int64]fall{}
		}
		return s
	}
	sims := make([]*sim, 1+r.Intn(3))
	for i := range sims {
		sims[i] = newSim(map[int64]int{})
		for watch := range int64(1 + r.Intn(3)) {
			sims[i].next[watch] = 0
		}
	}
	for range 80 {
		now = now.Add(time.Duration(r.Intn(400)) * time.Millisecond)
		if r.Intn(30) == 0 { // a watch that comes back, on a new stream, and reads from the start
			sims = append(sims, newSim(map[int64]int{0: 0}))
		}
		s := sims[r.Intn(len(sims))]
		s.send(t, now, all, int64(r.Intn(len(s.next))), r.Intn(size+1))
	}
	for _, s := range sims {
		for watch := range int64(len(s.next)) {
			for s.next[watch] < len(all) {
				now = now.Add(time.Millisecond)
				s.send(t, now, all, watch, max(size, 1))
			}
		}
	}
	return sims
}

// checkOnceAndInOrder: every response leaves exactly once, and those the flag did not mark
// leave in the order they came.
func checkOnceAndInOrder(t *testing.T, s *sim) {
	t.Helper()
	seen, last := map[int]bool{}, 0
	for _, o := range s.delivered() {
		if seen[o.Pos] {
			t.Fatalf("response %d left twice", o.Pos)
		}
		seen[o.Pos] = true
		if o.Did == "" || o.Did == record.DidHeld || o.Did == record.DidDoubled {
			if o.Pos < last {
				t.Fatalf("response %d left after %d without a mark that lets it", o.Pos, last)
			}
			last = o.Pos
		}
		if o.At.Before(s.given[o.Pos-1]) {
			t.Fatalf("response %d leaves before it came", o.Pos)
		}
	}
	if len(seen) != len(s.in) {
		t.Fatalf("%d of %d responses left", len(seen), len(s.in))
	}
}

// eachWatch is what each watch was sent: its events in the order they got there.
func eachWatch(t *testing.T, s *sim) map[int64][]*mvccpb.Event {
	got := map[int64][]*mvccpb.Event{}
	for _, o := range s.delivered() {
		var r pb.WatchResponse
		if err := proto.Unmarshal(o.Bytes, &r); err != nil {
			t.Fatal(err)
		}
		got[r.WatchId] = append(got[r.WatchId], r.Events...)
	}
	return got
}

// wantSwapped is etcd's order with the next change of ghost moved directly ahead of the first
// update, which is what two responses must give.
func wantSwapped(all []*mvccpb.Event) (want []*mvccpb.Event, change, next int64) {
	for _, e := range all {
		rev := e.Kv.ModRevision
		if string(e.Kv.Key) == ghost && e.Kv.CreateRevision != rev {
			if change == 0 {
				change = rev
			} else if next == 0 {
				next = rev
			}
		}
	}
	i, j := int(change)-1, int(next)-1
	return slices.Insert(slices.Delete(slices.Clone(all), j, j+1), i, all[j]), change, next
}

// swapRound holds every watch of every stream that did not end to the exact order.
func swapRound(t *testing.T, r *rand.Rand) (swaps int) {
	all, size := rowHistory(r), 1+r.Intn(2)*4
	apart, change, next := wantSwapped(all)
	together := slices.Clone(all) // both in one response: they change places
	together[change-1], together[next-1] = together[next-1], together[change-1]
	same := func(a, b *mvccpb.Event) bool { return proto.Equal(a, b) }
	for _, s := range streams(t, r, swapBreak(0), all, size) {
		if s.ended {
			continue
		}
		checkOnceAndInOrder(t, s)
		for watch, got := range eachWatch(t, s) {
			want := apart
			if s.falls[watch].one {
				want = together
			}
			// Decoded as the watch decodes it, so that the bytes etcd does not name count too.
			var r pb.WatchResponse
			if err := proto.Unmarshal(encodeFor(t, watch, want...), &r); err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(got, r.Events, same) {
				t.Fatalf("watch %d, fall %+v, got %v, want %v", watch, s.falls[watch], got, want)
			}
			swaps++
		}
	}
	return swaps
}

func doubleRound(t *testing.T, r *rand.Rand) (copies int) {
	all := rowHistory(r)
	b := flagged(record.FlagDoubleChange, "CREATE", 0)
	for _, s := range streams(t, r, b, all, 4) {
		checkOnceAndInOrder(t, s)
		for _, o := range s.out {
			watch, revs := revisions(t, s.in[o.Pos-1])
			want, did := s.in[o.Pos-1], ""
			if i := slices.Index(revs, 2); i >= 0 {
				// The history has one change a revision, from 1 on.
				events := all[revs[0]-1 : revs[len(revs)-1]]
				want, did = encodeFor(t, watch, slices.Insert(slices.Clone(events), i, events[i])...), record.DidDoubled
				copies++
			}
			if !bytes.Equal(o.Bytes, want) || o.Did != did || !o.At.Equal(s.given[o.Pos-1]) {
				t.Fatalf("response %d: did %q at %v", o.Pos, o.Did, o.At.Sub(t0))
			}
		}
	}
	return copies
}

func earlyRound(t *testing.T, r *rand.Rand) (passes int) {
	all := rowHistory(r)
	b := earlyBreak(0)
	var release time.Time // of the create, set by the first stream that is given it
	sims := streams(t, r, b, all, 2)
	for _, s := range sims {
		for _, o := range s.out {
			if _, revs := revisions(t, s.in[o.Pos-1]); slices.Contains(revs, 2) {
				if first := s.given[o.Pos-1].Add(2 * time.Second); release.IsZero() || first.Before(release) {
					release = first
				}
			}
		}
	}
	for _, s := range sims {
		checkOnceAndInOrder(t, s)
		passes += checkEarlyStream(t, s, release)
	}
	return passes
}

// checkEarlyStream holds each response against the simple rule, in the order they came.
func checkEarlyStream(t *testing.T, s *sim, release time.Time) (passes int) {
	t.Helper()
	line := t0 // when the latest response that waits its turn leaves
	for i, in := range s.in {
		now := s.given[i]
		_, revs := revisions(t, in)
		want := Out{At: now}
		switch {
		case slices.Contains(revs, 2) && release.After(now):
			want = Out{At: release, Did: record.DidHeld}
		case len(revs) == 0 && line.After(now):
			want = Out{At: now, Did: record.DidOvertook}
			passes++
		}
		if want.Did != record.DidOvertook {
			if line.After(want.At) {
				want.At = line
			}
			line = want.At
		}
		j := slices.IndexFunc(s.out, func(o Out) bool { return o.Pos == i+1 })
		if got := s.out[j]; !got.At.Equal(want.At) || got.Did != want.Did || !bytes.Equal(got.Bytes, in) {
			t.Fatalf("response %d: got %v %q, want %v %q", i+1, got.At.Sub(t0), got.Did, want.At.Sub(t0), want.Did)
		}
	}
	return passes
}

func TestRandomOrdersOfTheWatchRows(t *testing.T) {
	seed := *seedFlag
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	t.Logf("seed %d; repeat with -args -seed=%d", seed, seed)
	for name, round := range map[string]func(*testing.T, *rand.Rand) int{
		"swap": swapRound, "double": doubleRound, "early progress": earlyRound,
	} {
		t.Run(name, func(t *testing.T) {
			r, met := rand.New(rand.NewSource(seed)), 0
			for i := 0; i < 500 && !t.Failed(); i++ {
				met += round(t, r)
			}
			// Rounds that never meet the change would pass while testing nothing.
			if met < 500 {
				t.Errorf("seed %d: the change was met %d times", seed, met)
			}
		})
	}
}
