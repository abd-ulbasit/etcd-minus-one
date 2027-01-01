package breaks

import (
	"bytes"
	"math"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"
)

// withChange returns response with each event of the change repeated: 0 times hides it, 2 times doubles
// it. The change is every event of the flag's key at revision rev, from place from on. It also returns
// how many events that is.
func withChange(response *pb.WatchResponse, from int, rev int64, times int) (*pb.WatchResponse, int) {
	want := proto.Clone(response).(*pb.WatchResponse)
	want.Events = nil
	size := 0
	for i, e := range response.Events {
		n := 1
		if i >= from && string(e.GetKv().GetKey()) == ghost && e.GetKv().GetModRevision() == rev {
			n = times
			size++
		}
		want.Events = append(want.Events, slices.Repeat([]*mvccpb.Event{e}, n)...)
	}
	return want, size
}

// firstDelete is the place of the first delete of the flag's key above a revision, or -1. It does not
// use the code under test to find it, and neither does firstCreate.
func firstDelete(events []*mvccpb.Event, above int64) int {
	return slices.IndexFunc(events, func(e *mvccpb.Event) bool {
		return string(e.GetKv().GetKey()) == ghost && e.GetType() == mvccpb.Event_DELETE &&
			e.GetKv().GetModRevision() > above
	})
}

// firstCreate is the place of the first create of the flag's key, or -1.
func firstCreate(events []*mvccpb.Event) int {
	return slices.IndexFunc(events, func(e *mvccpb.Event) bool {
		return string(e.GetKv().GetKey()) == ghost && e.GetType() == mvccpb.Event_PUT &&
			e.GetKv().GetCreateRevision() == e.GetKv().GetModRevision()
	})
}

// checkDoubled wants the change twice in sent and all else as it was, and returns how many events the
// change has. What came before the picked event is not part of the change.
func checkDoubled(t *testing.T, in, sent *pb.WatchResponse, pickedBefore bool, rev int64) int {
	t.Helper()
	from := 0
	if !pickedBefore {
		from = firstCreate(in.Events)
	}
	if from < 0 {
		t.Fatalf("double-change: took a message without a create for the change: %v", in)
	}
	want, size := withChange(in, from, rev, 2)
	if !proto.Equal(sent, want) {
		t.Fatalf("double-change: sent %v, want %v", sent, want)
	}
	return size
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
			pickedBefore := b.found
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
					given += checkDoubled(t, &in, &sent, pickedBefore, b.revision)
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
	// On both sides of the mark of -after, and at it.
	f.Add(encode(f, del(markAt), del(8), put("k", 11), del(12)))
	f.Fuzz(func(t *testing.T, data []byte) {
		fuzzRows(t, data)
		for _, late := range []time.Duration{0, time.Second} {
			fuzzSkip(t, data, newBreak(late), late, math.MinInt64)
			// With -after: armed, only a delete above the mark counts. Never armed, none does.
			armed := marked("skip-change", "DELETE", late)
			arm(t, armed)
			fuzzSkip(t, data, armed, late, markAt)
			fuzzSkip(t, data, marked("skip-change", "DELETE", late), late, math.MaxInt64)
		}
	})
}

// fuzzSkip gives -skip-change the response. The change is the first delete above the revision.
func fuzzSkip(t *testing.T, data []byte, b *Break, late time.Duration, above int64) {
	out, err := b.NewStream().Step(t0, data)
	if err != nil {
		return
	}
	var in pb.WatchResponse
	if err := proto.Unmarshal(data, &in); err != nil {
		t.Fatalf("accepted what cannot be decoded: %v", err)
	}
	if late > 0 {
		if len(out) != 1 || !bytes.Equal(out[0].Bytes, data) {
			t.Fatalf("the twin changed a response: %v", out)
		}
		return
	}
	// The change is cut from its first event on. What the message has before it has to stay.
	want, cutCount := &in, 0
	if at := firstDelete(in.Events, above); at >= 0 {
		want, cutCount = withChange(&in, at, in.Events[at].GetKv().GetModRevision(), 0)
	}
	if len(out) == 0 {
		if cutCount == 0 || cutCount != len(in.Events) {
			t.Fatalf("dropped a response with %d events, %d of them the change", len(in.Events), cutCount)
		}
		return
	}
	var got pb.WatchResponse
	if err := proto.Unmarshal(out[0].Bytes, &got); err != nil {
		t.Fatalf("sent what cannot be decoded: %v", err)
	}
	if !proto.Equal(&got, want) {
		t.Fatalf("sent %v, want %v", &got, want)
	}
	if cutCount == 0 && !bytes.Equal(out[0].Bytes, data) {
		t.Fatal("changed a response the flag did not claim")
	}
}
