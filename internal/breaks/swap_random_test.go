package breaks

import (
	"math/rand"
	"slices"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"
)

// The swap round of TestRandomOrdersOfTheWatchRows, and what it expects of each watch.

// fall is how etcd's responses to a watch fall around the change and the next one of row 2.
type fall struct {
	at           int  // the change is this event of its response
	one, refused bool // both are in one response; moving them would move other events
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
