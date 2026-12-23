package minus

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Many streams at once, with the picked change somewhere in each, and messages that pile up.
func TestRandomStreamsAreLoggedAsTheyWere(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	for _, late := range []time.Duration{0, 50 * time.Millisecond} {
		randomStreams(t, rand.New(rand.NewPCG(seed, uint64(late))), late)
	}
}

// expected is what one stream should get, and the did of each line.
type expected struct {
	sent, got [][]byte
	did       []string
}

func randomStream(t *testing.T, r *rand.Rand, late time.Duration) (e expected) {
	t.Helper()
	held := false
	for i := range 3 + r.IntN(30) {
		other := change(mvccpb.Event_PUT, keep, int64(10+i))
		events := [][]*mvccpb.Event{{}, {other}, {gone}, {gone, other}}[r.IntN(4)]
		in := response(t, events...)
		e.sent = append(e.sent, in)
		hasGone := len(events) > 0 && events[0] == gone
		switch {
		case late == 0 && hasGone:
			e.did = append(e.did, record.DidHid)
			if len(events) == 2 {
				e.got = append(e.got, response(t, other))
			}
			continue
		// The first one is held. Whether a later one is depends on the time it takes.
		case hasGone && !held:
			held = true
			e.did = append(e.did, record.DidHeld)
		case hasGone:
			e.did = append(e.did, "any")
		default:
			e.did = append(e.did, record.DidNothing)
		}
		e.got = append(e.got, in)
	}
	return e
}

func randomStreams(t *testing.T, r *rand.Rand, late time.Duration) {
	t.Helper()
	const streams = 8
	var all [streams]expected
	for i := range all {
		all[i] = randomStream(t, r, late)
	}
	etcd := standIn(func(_ any, s grpc.ServerStream) error {
		var n []byte
		if err := s.RecvMsg(&n); err != nil {
			return err
		}
		for _, m := range all[n[0]].sent {
			if err := s.SendMsg(&m); err != nil {
				return err
			}
		}
		return nil
	})
	p := start(t, serve(t, etcd), late)
	var open [streams]grpc.ClientStream
	for i := range open {
		open[i] = call(context.Background(), t, p.addr, rawWatch, []byte{byte(i)})
	}
	for i, s := range open {
		if got, end := receive(s); end != io.EOF || !slices.EqualFunc(got, all[i].got, bytes.Equal) {
			t.Errorf("late %v, stream %d: got %d messages and %v, want %d", late, i, len(got), end, len(all[i].got))
		}
	}
	checkLines(t, p.finished(t), all[:])
}

// checkLines finds each stream's expected messages by the number it sent, as streams may open in any order.
func checkLines(t *testing.T, log record.Log, all []expected) {
	t.Helper()
	which := map[int]int{}
	for _, m := range log.Messages() {
		for i := range all {
			if m.Dir == record.DirRequest && m.HashIn == sum([]byte{byte(i)}) {
				which[m.Stream] = i
			}
		}
	}
	seen := map[int]int{}
	for _, m := range log.Messages() {
		if m.Dir != record.DirResponse {
			continue
		}
		e, i := all[which[m.Stream]], seen[m.Stream]
		seen[m.Stream]++
		if m.Pos != i+1 || m.HashIn != sum(e.sent[i]) || (e.did[i] != "any" && m.Did != e.did[i]) {
			t.Errorf("stream %d, line %d: %+v, want did %q", m.Stream, i+1, m, e.did[i])
		}
	}
	for stream, i := range which {
		if seen[stream] != len(all[i].sent) {
			t.Errorf("stream %d has %d lines, want %d", stream, seen[stream], len(all[i].sent))
		}
	}
}
