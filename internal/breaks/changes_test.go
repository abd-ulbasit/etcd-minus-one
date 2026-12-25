package breaks

import (
	"bytes"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const keep = "/registry/configmaps/default/keep"

// created is the put that makes a key, updated a later put of it.
func created(key string, rev int64) *mvccpb.Event {
	return &mvccpb.Event{Kv: &mvccpb.KeyValue{Key: []byte(key), CreateRevision: rev, ModRevision: rev}}
}

func updated(key string, rev int64) *mvccpb.Event {
	return &mvccpb.Event{Kv: &mvccpb.KeyValue{Key: []byte(key), CreateRevision: 1, ModRevision: rev}}
}

// control is a response without events: progress, or the word that a watch was made or ended.
func control(t testing.TB, r *pb.WatchResponse) []byte {
	t.Helper()
	out, err := proto.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func flagged(name, typ string, late time.Duration) *Break {
	return New(Flag{Name: name, Type: typ, Key: ghost, Late: late})
}

func ms(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }

// gives runs one Step and wants exactly these messages, in this order. Pos 0 is the one given now.
func gives(t *testing.T, s *Stream, now time.Time, in []byte, want ...Out) {
	t.Helper()
	got, err := s.Step(now, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Pos != w.Pos || g.Keep != w.Keep || g.Did != w.Did || !g.At.Equal(w.At) || !bytes.Equal(g.Bytes, w.Bytes) {
			t.Errorf("message %d:\n got %+v at %v\nwant %+v at %v", i, g, g.At.Sub(t0), w, w.At.Sub(t0))
		}
	}
}

var held = Out{Keep: true}

func swapped(pos int, data []byte, at time.Time) Out {
	return Out{Pos: pos, Bytes: data, At: at, Did: record.DidSwapped}
}

func plain(pos int, data []byte, at time.Time) Out { return Out{Pos: pos, Bytes: data, At: at} }
