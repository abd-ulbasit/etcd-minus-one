package breaks

import (
	"bytes"
	"math/rand"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/protobuf/proto"
)

// writer is one of the two clients: it writes an update, hears what etcd said, and goes again.
type writer struct {
	call     Call
	mod      int64 // the revision the update on its way names, 0 if none is on its way
	accepted bool
}

// calls is what the two flags should do, kept beside them over one random order.
type calls struct {
	drop, stale *Break
	writers     [2]writer
	dropped     bool  // the drop flag had its update
	before      int64 // the revision before the first accepted update, 0 until then
	read        bool  // the stale flag had its read
}

// step sends a writer's update or gives it etcd's word.
func (c *calls) step(t *testing.T, r *rand.Rand, w *writer, late bool) {
	t.Helper()
	if w.mod == 0 {
		w.mod, w.call = 1+int64(r.Intn(100)), c.stale.Call(methodTxn)
		asks(t, w.call, t0, update(t, w.mod))
		v := asks(t, c.drop.Call(methodTxn), t0, update(t, w.mod))
		switch {
		case c.dropped && !untouched(v):
			t.Errorf("a later update: %+v", v)
		case !c.dropped && (v.Until.IsZero() || (v.Bytes == nil) != late):
			t.Errorf("the first update: %+v", v)
		}
		c.dropped = true
		return
	}
	accepted := r.Intn(2) == 0
	answers(t, w.call, t0, said(t, accepted), nil)
	if accepted && c.before == 0 {
		c.before = w.mod
	}
	w.mod = 0
}

// readOnce reads the one key and wants it altered, held or left, as the order so far says.
func (c *calls) readOnce(t *testing.T, late time.Duration) {
	t.Helper()
	call, v := reads(t, c.stale, get(t))
	held := answers(t, call, t0, []byte{}, nil)
	switch mine := c.before != 0 && !c.read; {
	case !mine && (!untouched(v) || !untouched(held)):
		t.Errorf("another read: %+v %+v", v, held)
	case mine && late == 0 && (!bytes.Equal(v.Bytes, atRevision(get(t), c.before)) || !untouched(held)):
		t.Errorf("the read after the update at %d: %+v %+v", c.before, v, held)
	case mine && late > 0 && (!untouched(v) || !held.Until.Equal(t0.Add(late))):
		t.Errorf("the read of the twin: %+v %+v", v, held)
	}
	c.read = c.read || c.before != 0
}

func TestRandomOrdersOfTwoWriters(t *testing.T) {
	seed := *seedFlag
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	t.Logf("seed %d; repeat with -args -seed=%d", seed, seed)
	r := rand.New(rand.NewSource(seed))
	read := 0
	for i := 0; i < 1000 && !t.Failed(); i++ {
		late := time.Duration(i%2*(1+r.Intn(3000))) * time.Millisecond
		c := calls{drop: dropping(late), stale: stale(late)}
		for range 2 + r.Intn(12) {
			if n := r.Intn(3); n < 2 {
				c.step(t, r, &c.writers[n], late > 0)
			} else {
				c.readOnce(t, late)
			}
		}
		if c.read {
			read++
		}
	}
	// Orders that never reach the read would pass while testing nothing.
	if read < 300 {
		t.Errorf("seed %d: only %d orders had a read after an accepted update", seed, read)
	}
}

// Request and answer run on different goroutines in minus, and calls run at the same time.
// Run it with -race: a missing lock does not always change an answer.
func TestCallsAtTheSameTime(t *testing.T) {
	for range 100 {
		b, sum := stale(0), make(chan int, 8)
		writes(t, b, update(t, 7), said(t, true), nil)
		for range cap(sum) {
			go func() {
				v, err := b.Call(methodRange).Request(t0, get(t))
				if err == nil && v.Bytes != nil {
					sum <- 1
				} else {
					sum <- 0
				}
			}()
		}
		altered := 0
		for range cap(sum) {
			altered += <-sum
		}
		if altered != 1 {
			t.Fatalf("%d reads altered, want 1", altered)
		}
	}
}

// FuzzCall gives the call flags any bytes as a request and as an answer. They may refuse
// them. What they send instead must still be readable and keep what came in.
func FuzzCall(f *testing.F) {
	f.Add(update(f, 3), said(f, true))
	f.Add(get(f), []byte{})
	f.Add([]byte{0xff}, []byte{0xff, 0xff})
	f.Fuzz(func(t *testing.T, request, answer []byte) {
		armed := stale(0)
		writes(t, armed, update(t, 7), said(t, true), nil)
		for _, c := range []struct {
			call Call
			read func([]byte) error
		}{
			{dropping(0).Call(methodTxn), isTxn},
			{stale(0).Call(methodTxn), isTxn},
			{armed.Call(methodRange), isRange},
			{losing(0).Call(methodTxn), isTxn},
			{compacting(0).Call(methodRange), isRange},
		} {
			v, err := c.call.Request(t0, request)
			if err != nil {
				continue
			}
			if v.Bytes != nil {
				if err := c.read(v.Bytes); err != nil {
					t.Fatalf("sent what cannot be decoded: %v", err)
				}
			}
			if c.call.Answer == nil {
				continue
			}
			// An error is fine, a crash is not. The second is how etcd refuses old history.
			c.call.Answer(t0, answer, nil)
			v, err = c.call.Answer(t0, nil, rpctypes.ErrGRPCCompacted)
			if err == nil && v.Instead != nil && isRange(v.Instead.Request) != nil {
				t.Fatalf("asks what cannot be decoded: %x", v.Instead.Request)
			}
		}
	})
}

func isTxn(data []byte) error   { return proto.Unmarshal(data, &pb.TxnRequest{}) }
func isRange(data []byte) error { return proto.Unmarshal(data, &pb.RangeRequest{}) }
