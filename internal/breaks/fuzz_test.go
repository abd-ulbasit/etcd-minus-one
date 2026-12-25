package breaks

import (
	"bytes"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"
)

// matches counts the events of the flag's key at revision rev.
func matches(events []*mvccpb.Event, rev int64) (n int) {
	for _, e := range events {
		if string(e.GetKv().GetKey()) == ghost && e.GetKv().GetModRevision() == rev {
			n++
		}
	}
	return n
}

// firstDelete is the place of the first delete of the flag's key, or -1. It does not use the code
// under test to find it, and neither does firstCreate.
func firstDelete(events []*mvccpb.Event) int {
	return slices.IndexFunc(events, func(e *mvccpb.Event) bool {
		return string(e.GetKv().GetKey()) == ghost && e.GetType() == mvccpb.Event_DELETE
	})
}

// firstCreate is the place of the first create of the flag's key, or -1.
func firstCreate(events []*mvccpb.Event) int {
	return slices.IndexFunc(events, func(e *mvccpb.Event) bool {
		return string(e.GetKv().GetKey()) == ghost && e.GetType() == mvccpb.Event_PUT &&
			e.GetKv().GetCreateRevision() == e.GetKv().GetModRevision()
	})
}

// fuzzRows gives the flags of rows 2 to 4 the same response twice. They may keep it, move its
// events or copy one, and must not lose any or make one up.
func fuzzRows(t *testing.T, data []byte) {
	for _, b := range []*Break{
		flagged("swap-change", "UPDATE", 0), flagged("double-change", "CREATE", 0), earlyBreak(0),
	} {
		s := b.NewStream()
		var given, got int
		for range 2 {
			picked := b.found
			out, err := s.Step(t0, data)
			if err != nil {
				return
			}
			var in pb.WatchResponse
			if err := proto.Unmarshal(data, &in); err != nil {
				t.Fatalf("accepted what cannot be decoded: %v", err)
			}
			given += len(in.Events)
			for _, o := range out {
				var sent pb.WatchResponse
				if err := proto.Unmarshal(o.Bytes, &sent); err != nil {
					t.Fatalf("sent what cannot be decoded: %v", err)
				}
				got += len(sent.Events)
				if b.flag.Name == "double-change" && o.Did != "" {
					from := 0
					if !picked { // what came before the picked event is not part of the change
						from = firstCreate(in.Events)
					}
					given += matches(in.Events[from:], b.revision)
				}
			}
		}
		if len(s.queue) == 0 && got != given {
			t.Fatalf("%s: %d events in, %d out", b.flag.Name, given, got)
		}
	}
}

func FuzzStep(f *testing.F) {
	f.Add(encode(f))
	f.Add(encode(f, del(5)))
	f.Add(encode(f, put("k", 4), del(5), put("k", 6)))
	f.Add([]byte{0x38, 0x01})
	f.Add([]byte{0xff, 0xff})
	f.Add(encode(f, created(ghost, 3), updated(ghost, 5), del(8)))
	// Two events of the key at one revision, and only the second one fits the flag. etcd refuses a
	// transaction that writes a key twice, but the fuzzer makes such messages.
	f.Add(encode(f, updated(ghost, 8), del(8)))
	f.Add(encode(f, del(3), created(ghost, 3)))
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzRows(t, data)
		for _, late := range []time.Duration{0, time.Second} {
			b := newBreak(late)
			out, err := b.NewStream().Step(t0, data)
			if err != nil {
				continue
			}
			var in pb.WatchResponse
			if err := proto.Unmarshal(data, &in); err != nil {
				t.Fatalf("accepted what cannot be decoded: %v", err)
			}
			if late > 0 && (len(out) != 1 || !bytes.Equal(out[0].Bytes, data)) {
				t.Fatalf("the twin changed a response: %v", out)
			}
			if late > 0 {
				continue
			}
			// The change is cut from its first event on. What the message has before it has to stay.
			at := firstDelete(in.Events)
			var rev int64
			cutCount, kept := 0, 0
			if at >= 0 {
				rev = in.Events[at].GetKv().GetModRevision()
				cutCount, kept = matches(in.Events[at:], rev), matches(in.Events[:at], rev)
			}
			if len(out) == 0 {
				if cutCount == 0 || cutCount != len(in.Events) {
					t.Fatalf("dropped a response with %d events, %d of them the change", len(in.Events), cutCount)
				}
				continue
			}
			var got pb.WatchResponse
			if err := proto.Unmarshal(out[0].Bytes, &got); err != nil {
				t.Fatalf("sent what cannot be decoded: %v", err)
			}
			if len(got.Events) != len(in.Events)-cutCount || at >= 0 && matches(got.Events, rev) != kept {
				t.Fatalf("%d events in, %d out, %d were the change", len(in.Events), len(got.Events), cutCount)
			}
			if cutCount == 0 && !bytes.Equal(out[0].Bytes, data) {
				t.Fatal("changed a response the flag did not claim")
			}
		}
	})
}
