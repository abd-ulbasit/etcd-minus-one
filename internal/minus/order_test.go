package minus

import (
	"context"
	"io"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// randomFlag decides at random: pass, hide, hold, keep, and release some of what it kept in any order.
func randomFlag(seed uint64) func() breaks.Step {
	r := rand.New(rand.NewPCG(seed, 0))
	return func() breaks.Step {
		pos := 0
		var kept []int
		return func(now time.Time, response []byte) ([]breaks.Out, error) {
			pos++
			var outs []breaks.Out
			r.Shuffle(len(kept), func(i, j int) { kept[i], kept[j] = kept[j], kept[i] })
			n := r.IntN(len(kept) + 1)
			if pos == randomAnswers {
				n = len(kept) // the last one lets everything go
			}
			for _, p := range kept[:n] {
				outs = append(outs, breaks.Out{At: now, Pos: p, Did: record.DidSwapped})
			}
			kept = kept[n:]
			switch r.IntN(4) {
			case 0:
				if pos < randomAnswers {
					kept = append(kept, pos)
					return append(outs, breaks.Out{Keep: true}), nil
				}
			case 1:
				if len(outs) == 0 {
					return nil, nil
				}
				return outs, nil // nothing about this one, so it is hidden
			case 2:
				until := now.Add(time.Duration(1+r.IntN(20)) * time.Millisecond)
				return append(outs, breaks.Out{At: until, Did: record.DidHeld}), nil
			}
			return append(outs, breaks.Out{At: now}), nil
		}
	}
}

const randomAnswers = 40

// Many random orders. Nothing here depends on how fast the machine is: what left, and in which
// order, is read from the log and held against what the client got.
func TestRandomVerdictsAreLoggedAsTheyWere(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	var sent [][]byte
	for i := range randomAnswers {
		sent = append(sent, marshal(t, &pb.WatchResponse{Header: &pb.ResponseHeader{Revision: int64(i + 1)}}))
	}
	etcd := answers(t, nil, sent...)
	for round := range uint64(30) {
		var mu sync.Mutex
		var in [][]byte
		p, _ := startWith(t, Options{Etcd: etcd, Break: watches(randomFlag(seed + round)), limit: roomy,
			dial: []grpc.DialOption{listen(&mu, &in)}})
		out, end := receive(call(context.Background(), t, p.addr, rawWatch, nil))
		if end != io.EOF {
			t.Fatalf("round %d: %v", round, end)
		}
		messages, _ := lines(p.finished(t), 1)
		mu.Lock()
		checkBothEnds(t, messages, in, out)
		mu.Unlock()
		checkOnceEach(t, messages, len(sent))
		if t.Failed() {
			t.Fatalf("round %d of seed %d", round, seed)
		}
	}
}

// checkOnceEach wants one line for every answer, and no held one before its time.
func checkOnceEach(t *testing.T, messages []record.Message, want int) {
	t.Helper()
	seen := map[int]bool{}
	for _, m := range messages {
		if m.Dir != record.DirResponse {
			continue
		}
		if seen[m.Pos] {
			t.Errorf("two lines for pos %d", m.Pos)
		}
		seen[m.Pos] = true
		if m.Did == record.DidHeld && m.TOut != 0 && m.TOut-m.TIn < time.Millisecond.Microseconds() {
			t.Errorf("pos %d: held, and left after %d us", m.Pos, m.TOut-m.TIn)
		}
	}
	if len(seen) != want {
		t.Errorf("%d lines for %d answers", len(seen), want)
	}
}
