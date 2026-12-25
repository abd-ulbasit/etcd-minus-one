package breaks

import (
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// field is one field of a message as it is on the wire.
func field(t testing.TB, number protowire.Number, m proto.Message) []byte {
	t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return protowire.AppendBytes(protowire.AppendTag(nil, number, protowire.BytesType), data)
}

func onMod(key string, mod int64) *pb.Compare {
	return &pb.Compare{Target: pb.Compare_MOD, Key: []byte(key),
		TargetUnion: &pb.Compare_ModRevision{ModRevision: mod}}
}

func putOp(key string) *pb.RequestOp {
	return &pb.RequestOp{Request: &pb.RequestOp_RequestPut{
		RequestPut: &pb.PutRequest{Key: []byte(key), Value: []byte("value")}}}
}

func getOp(key string) *pb.RequestOp {
	return &pb.RequestOp{Request: &pb.RequestOp_RequestRange{RequestRange: &pb.RangeRequest{Key: []byte(key)}}}
}

// write is a Txn as the API server writes one, built by hand so that a test knows every byte:
// an unknown field, the conditions, the put, the read if it fails, and one more unknown field.
func write(t testing.TB, key string, conditions ...*pb.Compare) []byte {
	t.Helper()
	out := unknown("before")
	for _, c := range conditions {
		out = append(out, field(t, 1, c)...)
	}
	out = append(out, field(t, 2, putOp(key))...)
	out = append(out, field(t, 3, getOp(key))...)
	return append(out, unknown("after")...)
}

func update(t testing.TB, mod int64) []byte { return write(t, ghost, onMod(ghost, mod)) }

func marshaled(t testing.TB, m proto.Message) []byte {
	t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// notUpdates are calls of Txn that are no update of ghost under a condition on its revision.
func notUpdates(t testing.TB) map[string][]byte {
	version := &pb.Compare{Target: pb.Compare_VERSION, Key: []byte(ghost),
		TargetUnion: &pb.Compare_Version{Version: 3}}
	greater := onMod(ghost, 3)
	greater.Result = pb.Compare_GREATER
	ranged := onMod(ghost, 3)
	ranged.RangeEnd = []byte(ghost + "z")
	remove := &pb.TxnRequest{Compare: []*pb.Compare{onMod(ghost, 3)}, Success: []*pb.RequestOp{{
		Request: &pb.RequestOp_RequestDeleteRange{RequestDeleteRange: &pb.DeleteRangeRequest{Key: []byte(ghost)}}}}}
	two := &pb.TxnRequest{Compare: []*pb.Compare{onMod(ghost, 3)}, Success: []*pb.RequestOp{putOp(ghost), putOp(keep)}}
	return map[string][]byte{
		"a create":                  write(t, ghost, onMod(ghost, 0)),
		"no condition":              write(t, ghost),
		"a condition on version":    write(t, ghost, version),
		"not on equal":              write(t, ghost, greater),
		"a condition on a range":    write(t, ghost, ranged),
		"a condition on another":    write(t, ghost, onMod(keep, 3)),
		"an update of another key":  write(t, keep, onMod(keep, 3)),
		"a second condition":        write(t, ghost, onMod(ghost, 3), version),
		"a delete":                  marshaled(t, remove),
		"two writes":                marshaled(t, two),
		"a read on a condition":     marshaled(t, &pb.TxnRequest{Compare: remove.Compare, Success: []*pb.RequestOp{getOp(ghost)}}),
		"nothing done when it does": marshaled(t, &pb.TxnRequest{Compare: remove.Compare}),
	}
}

// asks gives a request to a call and returns the verdict.
func asks(t testing.TB, c Call, now time.Time, request []byte) Verdict {
	t.Helper()
	if c.Request == nil {
		return Verdict{}
	}
	v, err := c.Request(now, request)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// answers gives an answer or a refusal to a call and returns the verdict.
func answers(t testing.TB, c Call, now time.Time, answer []byte, refused error) Verdict {
	t.Helper()
	if c.Answer == nil {
		return Verdict{}
	}
	v, err := c.Answer(now, answer, refused)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// untouched says that the message passes at once, as it came, with nothing asked besides.
func untouched(v Verdict) bool {
	return v.Bytes == nil && v.Until.IsZero() && v.First == nil && v.Instead == nil
}
