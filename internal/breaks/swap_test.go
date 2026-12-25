package breaks

import (
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func swapBreak(late time.Duration) *Break { return flagged(record.FlagSwapChange, "UPDATE", late) }

func TestSwapInOneMessageExchangesTheTwoAndNothingElse(t *testing.T) {
	b := swapBreak(0)
	in := encode(t, put(keep, 4), updated(ghost, 5), put(keep, 6), del(7), updated(ghost, 8))
	want := encode(t, put(keep, 4), del(7), put(keep, 6), updated(ghost, 5), updated(ghost, 8))
	gives(t, b.NewStream(), t0, in, swapped(0, want, t0))
	// Another stream, and a watch that comes back an hour later, get the same.
	hour := t0.Add(time.Hour)
	gives(t, b.NewStream(), hour, in, swapped(0, want, hour))
}

func TestSwapAcrossMessagesSendsTheNextChangeFirst(t *testing.T) {
	b := swapBreak(0)
	change, next := encode(t, updated(ghost, 5)), encode(t, del(8))
	between := encode(t, put(keep, 6))
	progress := control(t, &pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 7}, WatchId: 7})
	s, other := b.NewStream(), b.NewStream()
	gives(t, s, ms(0), change, held)
	gives(t, s, ms(1), between, held)
	gives(t, s, ms(2), progress, held)
	// Another stream is not held up, and swaps for itself.
	gives(t, other, ms(3), change, held)
	gives(t, s, ms(4), next, swapped(0, next, ms(4)), swapped(1, change, ms(4)),
		plain(2, between, ms(4)), plain(3, progress, ms(4)))
	gives(t, other, ms(5), next, swapped(0, next, ms(5)), swapped(1, change, ms(5)))
	// Once it is done, the stream is left alone.
	gives(t, s, ms(6), between, plain(0, between, ms(6)))
}

// What comes behind the change in its own response stays behind both, so the responses may move.
func TestSwapAcrossMessagesLeavesWhatFollowsTheChangeBehindBoth(t *testing.T) {
	s := swapBreak(0).NewStream()
	change, next := encode(t, updated(ghost, 4), put(keep, 5)), encode(t, del(6))
	gives(t, s, ms(0), change, held)
	gives(t, s, ms(1), next, swapped(0, next, ms(1)), swapped(1, change, ms(1)))
}

// Responses move whole. With another event before the change, or beside the next one, moving
// them would move that event too, so Step says so and minus ends.
func TestSwapRefusesToMoveOtherEventsBetweenResponses(t *testing.T) {
	for name, c := range map[string]struct {
		first, second []*mvccpb.Event
		want          string
	}{
		"between, beside the next one": {
			[]*mvccpb.Event{updated(ghost, 4)}, []*mvccpb.Event{put(keep, 5), updated(ghost, 6)},
			"the change at revision 4 is event 1 of 1 in one response, the next one at revision 6 event 2 of 2 in a later one",
		},
		"before the change": {
			[]*mvccpb.Event{put(keep, 3), updated(ghost, 4)}, []*mvccpb.Event{updated(ghost, 6)},
			"the change at revision 4 is event 2 of 2 in one response, the next one at revision 6 event 1 of 1 in a later one",
		},
		"behind the next one": {
			[]*mvccpb.Event{updated(ghost, 4)}, []*mvccpb.Event{updated(ghost, 6), put(keep, 7)},
			"the change at revision 4 is event 1 of 1 in one response, the next one at revision 6 event 1 of 2 in a later one",
		},
	} {
		s := swapBreak(0).NewStream()
		gives(t, s, ms(0), encode(t, c.first...), held)
		out, err := s.Step(ms(1), encode(t, c.second...))
		if err == nil || !strings.Contains(err.Error(), "watch 7") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v and %v, want an error with %q", name, out, err, c.want)
		}
	}
}

// The flag says UPDATE: the put that makes the key is not the change, though it is a put of it.
func TestSwapPicksTheUpdateNotTheCreate(t *testing.T) {
	s := swapBreak(0).NewStream()
	in := encode(t, created(ghost, 3))
	gives(t, s, t0, in, plain(0, in, t0))
	gives(t, s, t0, encode(t, updated(ghost, 5)), held)
	// A create may be the next change: the key was deleted and made again.
	again := encode(t, created(ghost, 9))
	gives(t, s, ms(1), again, swapped(0, again, ms(1)), swapped(2, encode(t, updated(ghost, 5)), ms(1)))
}

// Two watches of one stream. Each gets its own two in the other order.
func TestSwapOnTwoWatchesOfOneStream(t *testing.T) {
	s := swapBreak(0).NewStream()
	a1, b1 := encodeFor(t, 1, updated(ghost, 5)), encodeFor(t, 2, updated(ghost, 5))
	a2, b2 := encodeFor(t, 1, del(8)), encodeFor(t, 2, del(8))
	gives(t, s, ms(0), a1, held)
	gives(t, s, ms(1), b1, held)
	// The second watch's next change goes right before its own change, which is behind a1.
	gives(t, s, ms(2), b2, held)
	gives(t, s, ms(3), a2, swapped(0, a2, ms(3)), swapped(1, a1, ms(3)),
		swapped(3, b2, ms(3)), swapped(2, b1, ms(3)))
}

func TestSwapWaitsForTheWatchThatWasSentTheChange(t *testing.T) {
	s := swapBreak(0).NewStream()
	a, fresh := encodeFor(t, 1, updated(ghost, 5)), encodeFor(t, 2, del(8))
	gives(t, s, ms(0), a, held)
	// Watch 2 never got the change: its message stays behind, as it came.
	gives(t, s, ms(1), fresh, held)
	other := encodeFor(t, 1, put(keep, 9))
	gives(t, s, ms(2), other, held)
	next := encodeFor(t, 1, del(8))
	gives(t, s, ms(3), next, swapped(0, next, ms(3)), swapped(1, a, ms(3)),
		plain(2, fresh, ms(3)), plain(3, other, ms(3)))
}

// A watch that ends never gets the next change. What it was sent leaves in etcd's order.
func TestSwapLetsGoWhenTheWatchIsCancelled(t *testing.T) {
	s := swapBreak(0).NewStream()
	change := encode(t, updated(ghost, 5))
	cancelled := control(t, &pb.WatchResponse{WatchId: 7, Canceled: true})
	gives(t, s, ms(0), change, held)
	gives(t, s, ms(1), cancelled, plain(1, change, ms(1)), plain(0, cancelled, ms(1)))
}

func TestSwapTwinHoldsAndSwapsNothing(t *testing.T) {
	s := swapBreak(2 * time.Second).NewStream()
	change, next := encode(t, updated(ghost, 5)), encode(t, del(8))
	gives(t, s, ms(0), change, Out{Bytes: change, At: ms(2000), Did: record.DidHeld})
	gives(t, s, ms(1), next, plain(0, next, ms(2000)))
}

// What a twin holds is the change, whatever type it is, and not the create before it.
func TestTwinPicksTheSameChangeAsItsBreak(t *testing.T) {
	for _, c := range []struct {
		flag, typ string
		want      int64
	}{
		{record.FlagSwapChange, "UPDATE", 5},
		{record.FlagDoubleChange, "CREATE", 3},
		{record.FlagEarlyProgress, "CREATE", 3},
	} {
		s := flagged(c.flag, c.typ, time.Second).NewStream()
		for _, e := range []*mvccpb.Event{created(ghost, 3), updated(ghost, 5)} {
			out, err := s.Step(t0, encode(t, e))
			if err != nil || len(out) != 1 {
				t.Fatalf("%s: %v %v", c.flag, out, err)
			}
			if isHeld := out[0].Did == record.DidHeld; isHeld != (e.Kv.ModRevision == c.want) {
				t.Errorf("%s: revision %d held is %v", c.flag, e.Kv.ModRevision, isHeld)
			}
		}
	}
}

// One transaction gives several keys one revision, and a later one does not make a key the
// flag's. Only the key and the revision together say which event is which.
func TestSwapTellsTheChangesByKeyAndRevision(t *testing.T) {
	s := swapBreak(0).NewStream()
	in := encode(t, put(keep, 5), updated(ghost, 5), del(8))
	gives(t, s, ms(0), in, swapped(0, encode(t, put(keep, 5), del(8), updated(ghost, 5)), ms(0)))
	// Another key's later change is not the next one of the key.
	gives(t, s, ms(1), encode(t, updated(ghost, 5), put(keep, 9)), held)
}

// The next change is told by its revision, not by its place. etcd puts it behind, but if a
// message had it ahead, the two still change places, the first in it too.
func TestSwapExchangesWhereverTheNextOneStands(t *testing.T) {
	s := swapBreak(0).NewStream()
	in := encode(t, del(8), updated(ghost, 5))
	gives(t, s, ms(0), in, swapped(0, encode(t, updated(ghost, 5), del(8)), ms(0)))
}
