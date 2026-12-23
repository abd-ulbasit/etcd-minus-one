package breaks

import (
	"bytes"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/proto"
)

// matches counts the events of the flag's key, and those among them at revision rev.
func matches(response *pb.WatchResponse, rev int64) (n int) {
	for _, e := range response.Events {
		if string(e.GetKv().GetKey()) == ghost && e.GetKv().GetModRevision() == rev {
			n++
		}
	}
	return n
}

func FuzzStep(f *testing.F) {
	f.Add(encode(f))
	f.Add(encode(f, del(5)))
	f.Add(encode(f, put("k", 4), del(5), put("k", 6)))
	f.Add([]byte{0x38, 0x01})
	f.Add([]byte{0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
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
			rev, found := int64(0), false
			for _, e := range in.Events {
				if e.GetType().String() == "DELETE" && string(e.GetKv().GetKey()) == ghost {
					rev, found = e.GetKv().GetModRevision(), true
					break
				}
			}
			cutCount := 0
			if found {
				cutCount = matches(&in, rev)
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
			if len(got.Events) != len(in.Events)-cutCount || found && matches(&got, rev) != 0 {
				t.Fatalf("%d events in, %d out, %d were the change", len(in.Events), len(got.Events), cutCount)
			}
			if cutCount == 0 && !bytes.Equal(out[0].Bytes, data) {
				t.Fatal("changed a response the flag did not claim")
			}
		}
	})
}
