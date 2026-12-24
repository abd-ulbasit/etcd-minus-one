package minus

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func requestOp(m proto.Message) *pb.RequestOp {
	switch r := m.(type) {
	case *pb.PutRequest:
		return &pb.RequestOp{Request: &pb.RequestOp_RequestPut{RequestPut: r}}
	case *pb.RangeRequest:
		return &pb.RequestOp{Request: &pb.RequestOp_RequestRange{RequestRange: r}}
	}
	return &pb.RequestOp{Request: &pb.RequestOp_RequestDeleteRange{RequestDeleteRange: m.(*pb.DeleteRangeRequest)}}
}

func TestSaysWhatARequestAsks(t *testing.T) {
	k, end := []byte("k"), []byte("l")
	set := func(n int64) record.Number { return record.Number{Set: true, N: n} }
	version := &pb.Compare{Target: pb.Compare_VERSION, Key: []byte("c"), TargetUnion: &pb.Compare_Version{Version: 2}}
	mod := &pb.Compare{Target: pb.Compare_MOD, Key: k, TargetUnion: &pb.Compare_ModRevision{}}
	read, other := &pb.RangeRequest{Key: []byte("other")}, &pb.RangeRequest{Key: k, Revision: 3, Limit: 2}
	for name, c := range map[string]struct {
		method  string
		request proto.Message
		want    record.CallRequest
	}{
		"a list": {"Range", &pb.RangeRequest{Key: k, RangeEnd: end, Revision: 4, Limit: 500},
			record.CallRequest{Op: "range", Key: "k", End: "l", Asked: 4, Condition: set(-1), Limit: 500}},
		"a put": {"Put", &pb.PutRequest{Key: k, Value: []byte("secret")},
			record.CallRequest{Op: "put", Key: "k", Condition: set(-1)}},
		"a delete": {"DeleteRange", &pb.DeleteRangeRequest{Key: k, RangeEnd: end},
			record.CallRequest{Op: "delete", Key: "k", End: "l", Condition: set(-1)}},
		"a compaction": {"Compact", &pb.CompactionRequest{Revision: 7},
			record.CallRequest{Op: "compact", Asked: 7, Condition: set(-1)}},
		"a create": {"Txn", &pb.TxnRequest{Compare: []*pb.Compare{mod}, Success: []*pb.RequestOp{
			requestOp(read), requestOp(&pb.PutRequest{Key: k})}},
			record.CallRequest{Op: "put", Key: "k", Condition: set(0)}},
		"a delete in a Txn": {"Txn", &pb.TxnRequest{Success: []*pb.RequestOp{requestOp(&pb.DeleteRangeRequest{Key: k})}},
			record.CallRequest{Op: "delete", Key: "k", Condition: set(-1)}},
		"a Txn that only reads": {"Txn", &pb.TxnRequest{Compare: []*pb.Compare{version},
			Success: []*pb.RequestOp{requestOp(other), requestOp(read)}},
			record.CallRequest{Op: "range", Key: "k", Asked: 3, Condition: set(-1), Limit: 2}},
		"a Txn that only compares": {"Txn", &pb.TxnRequest{Compare: []*pb.Compare{version}},
			record.CallRequest{Op: "range", Key: "c", Condition: set(-1)}},
		"a Txn that only reads on failure": {"Txn", &pb.TxnRequest{Failure: []*pb.RequestOp{requestOp(read)}},
			record.CallRequest{Op: "range", Key: "other", Condition: set(-1)}},
	} {
		got, err := callFields(kvService+c.method, record.DirRequest, marshal(t, c.request))
		if err != nil || got.CallAnswer != nil || !reflect.DeepEqual(*got.CallRequest, c.want) {
			t.Errorf("%s: got %+v %v, want %+v", name, got.CallRequest, err, c.want)
		}
	}
}

func TestSaysWhatAnAnswerHeld(t *testing.T) {
	header := &pb.ResponseHeader{Revision: 9}
	keys := []*mvccpb.KeyValue{{ModRevision: 5}, {ModRevision: 8}, {ModRevision: 2}}
	ranged := &pb.RangeResponse{Header: header, Count: 3, Kvs: keys}
	for name, c := range map[string]struct {
		method string
		answer proto.Message
		want   record.CallAnswer
	}{
		"a list":           {"Range", ranged, record.CallAnswer{Revision: 9, Count: 3, Newest: 8, Accepted: true}},
		"a part of a list": {"RangeStream", &pb.RangeStreamResponse{RangeResponse: ranged}, record.CallAnswer{Revision: 9, Count: 3, Newest: 8, Accepted: true}},
		"a put":            {"Put", &pb.PutResponse{Header: header, PrevKv: keys[0]}, record.CallAnswer{Revision: 9, Newest: 5, Accepted: true}},
		"a delete":         {"DeleteRange", &pb.DeleteRangeResponse{Header: header, Deleted: 1, PrevKvs: keys[:1]}, record.CallAnswer{Revision: 9, Count: 1, Newest: 5, Accepted: true}},
		"a compaction":     {"Compact", &pb.CompactionResponse{Header: header}, record.CallAnswer{Revision: 9, Accepted: true}},
		"a refused update": {"Txn", &pb.TxnResponse{Header: header, Responses: []*pb.ResponseOp{
			{Response: &pb.ResponseOp_ResponseRange{ResponseRange: ranged}},
			{Response: &pb.ResponseOp_ResponseDeleteRange{ResponseDeleteRange: &pb.DeleteRangeResponse{Deleted: 2}}},
		}}, record.CallAnswer{Revision: 9, Count: 5, Newest: 8}},
	} {
		got, err := callFields(kvService+c.method, record.DirResponse, marshal(t, c.answer))
		if err != nil || got.CallRequest != nil || *got.CallAnswer != c.want {
			t.Errorf("%s: got %+v %v, want %+v", name, got.CallAnswer, err, c.want)
		}
	}
	for _, method := range []string{kvService + "Range", "/etcdserverpb.Lease/LeaseGrant"} {
		if _, err := callFields(method, record.DirResponse, []byte{0xff}); err == nil {
			t.Errorf("%s: read what cannot be read", method)
		}
	}
}

// Whatever a message holds, reading it for the log does not panic, and what comes out is either
// refused or makes a line that the reader of the log accepts.
func FuzzCallFields(f *testing.F) {
	for _, m := range []proto.Message{
		&pb.RangeRequest{Key: []byte("k")},
		&pb.TxnRequest{Compare: []*pb.Compare{{Target: pb.Compare_MOD, Key: []byte("k")}}},
		&pb.TxnResponse{Header: &pb.ResponseHeader{Revision: 2}},
		&pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 2}, Count: -1},
	} {
		f.Add(marshal(f, m), uint8(0), true)
		f.Add(marshal(f, m), uint8(4), false)
	}
	methods := []string{"Compact", "DeleteRange", "Put", "Range", "Txn", "RangeStream"}
	f.Fuzz(func(t *testing.T, data []byte, which uint8, isRequest bool) {
		method, dir := kvService+methods[int(which)%len(methods)], record.DirResponse
		if isRequest {
			dir = record.DirRequest
		}
		call, err := callFields(method, dir, data)
		if err != nil {
			return
		}
		path := filepath.Join(t.TempDir(), "minus.jsonl")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}}
		writer, err := record.NewWriter(file, record.MinusFile, run)
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Add(record.Open{Stream: 1, Method: method, T: 1}); err != nil {
			t.Fatal(err)
		}
		line := record.Message{Stream: 1, Dir: dir, Pos: 1, TIn: 1, HashIn: hash(data), CallIn: call}
		if writer.Add(line) != nil {
			return // refused, and minus stops
		}
		if err := writer.End(); err != nil {
			t.Fatal(err)
		}
		if _, err := record.ReadLog(path); err != nil {
			t.Errorf("written and then refused: %v", err)
		}
	})
}
