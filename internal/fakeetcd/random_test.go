package fakeetcd

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

var seed = flag.Uint64("seed", 0, "replay the random order with this seed; 0 takes one from the clock")

// follower is what one watch should still get, kept as simply as possible.
type follower struct {
	keys []string
	ch   clientv3.WatchChan
	from int64            // where the client last asked to start
	next int64            // where it would ask to start now
	sent map[string]int64 // per key, the last revision sent since it asked
}

type written struct {
	typ, key string
	rev      int64
}

// owed is the oldest change of key that Send should give this watch now.
func (f *follower) owed(log []written, key string) (written, bool) {
	for _, w := range log {
		if w.key == key && w.rev >= f.from && w.rev > f.sent[key] {
			return w, true
		}
	}
	return written{}, false
}

// What Send owes depends on the order of the calls and on where the client resumes, so we try many
// orders. Two clients make two streams, and one of them watches two keys.
func TestRandomOrdersGiveEachWatchWhatItIsOwed(t *testing.T) {
	first := *seed
	if first == 0 {
		first = uint64(time.Now().UnixNano())
	}
	for n := first; n < first+10 && !t.Failed(); n++ {
		t.Run(fmt.Sprintf("seed=%d", n), func(t *testing.T) { randomOrder(t, rand.New(rand.NewPCG(n, 0))) })
	}
}

func randomOrder(t *testing.T, r *rand.Rand) {
	s := Start(t)
	watching := func(key string, keys []string, opts ...clientv3.OpOption) *follower {
		c, ctx := connect(t, s)
		opts = append(opts, clientv3.WithRev(1))
		return &follower{keys: keys, ch: c.Watch(ctx, key, opts...), from: 1, next: 1, sent: map[string]int64{}}
	}
	followers := []*follower{
		watching("d/", []string{"d/a", "d/b"}, clientv3.WithPrefix()),
		watching("e", []string{"e"}),
	}
	waitForWatches(t, s, 2)

	var log []written
	exists := map[string]bool{}
	rev := int64(1)
	for step := 0; step < 40 && !t.Failed(); step++ {
		f := followers[r.IntN(len(followers))]
		key := f.keys[r.IntN(len(f.keys))]
		switch r.IntN(8) {
		case 0, 1, 2:
			typ := "PUT"
			if exists[key] && r.IntN(2) == 0 {
				typ = "DELETE"
			}
			exists[key], rev = typ == "PUT", rev+1
			s.Write(typ, key)
			log = append(log, written{typ, key, rev})
		case 3, 4, 5:
			if w, ok := f.owed(log, key); ok {
				s.Send(key)
				expect(t, f.ch, fmt.Sprintf("%s %s %d", w.typ, w.key, w.rev))
				f.sent[key], f.next = w.rev, w.rev+1
			}
		case 6:
			s.Progress()
			for _, f := range followers {
				expect(t, f.ch, fmt.Sprintf("progress %d", rev))
				f.next = rev + 1
			}
		case 7:
			s.Disconnect()
			waitForWatches(t, s, 2)
			for _, f := range followers {
				f.from, f.sent = f.next, map[string]int64{}
			}
		}
	}
}
