package minus

import (
	"fmt"
	"log"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const kvService = "/etcdserverpb.KV/"

// callMessages are the methods of the KV service whose messages have call fields, each with an
// empty request and answer to read into.
var callMessages = map[string]func() (request, answer proto.Message){
	kvService + "Range": func() (proto.Message, proto.Message) { return &pb.RangeRequest{}, &pb.RangeResponse{} },
	kvService + "RangeStream": func() (proto.Message, proto.Message) {
		return &pb.RangeRequest{}, &pb.RangeStreamResponse{}
	},
	kvService + "Put": func() (proto.Message, proto.Message) { return &pb.PutRequest{}, &pb.PutResponse{} },
	kvService + "DeleteRange": func() (proto.Message, proto.Message) {
		return &pb.DeleteRangeRequest{}, &pb.DeleteRangeResponse{}
	},
	kvService + "Txn":     func() (proto.Message, proto.Message) { return &pb.TxnRequest{}, &pb.TxnResponse{} },
	kvService + "Compact": func() (proto.Message, proto.Message) { return &pb.CompactionRequest{}, &pb.CompactionResponse{} },
}

func isCall(method string) bool { return callMessages[method] != nil }

// mustCallFields ends the program on a message it cannot read: its line would be a hole.
func mustCallFields(method, dir string, data []byte) *record.Call {
	call, err := callFields(method, dir, data)
	if err != nil {
		log.Fatalf("reading a %s of %s for the message log, %d bytes: %v", dir, method, len(data), err)
	}
	return call
}

// callFields reads what the log keeps of a message of a call: never a stored value.
func callFields(method, dir string, data []byte) (*record.Call, error) {
	empty := callMessages[method]
	if empty == nil {
		return nil, fmt.Errorf("%s is not a call with fields", method)
	}
	request, answer := empty()
	read := answer
	if dir == record.DirRequest {
		read = request
	}
	if err := proto.Unmarshal(data, read); err != nil {
		return nil, err
	}
	if dir == record.DirRequest {
		return &record.Call{CallRequest: requestFields(read)}, nil
	}
	return &record.Call{CallAnswer: answerFields(read)}, nil
}

func requestFields(request proto.Message) *record.CallRequest {
	none := record.Number{Set: true, N: -1}
	switch r := request.(type) {
	case *pb.RangeRequest:
		return &record.CallRequest{Op: record.CallRange, Key: string(r.Key), End: string(r.RangeEnd),
			Asked: r.Revision, Condition: none, Limit: r.Limit}
	case *pb.PutRequest:
		return &record.CallRequest{Op: record.CallPut, Key: string(r.Key), Condition: none}
	case *pb.DeleteRangeRequest:
		return &record.CallRequest{Op: record.CallDelete, Key: string(r.Key), End: string(r.RangeEnd), Condition: none}
	case *pb.CompactionRequest:
		return &record.CallRequest{Op: record.CallCompact, Asked: r.Revision, Condition: none}
	}
	return txnFields(request.(*pb.TxnRequest))
}

// txnFields says what the success part does: its first write, or its first read if it writes
// nothing. A Txn without either is described by what it compares.
func txnFields(t *pb.TxnRequest) *record.CallRequest {
	fields := txnOp(t.Success)
	if fields == nil {
		fields = &record.CallRequest{Op: record.CallRange}
		if len(t.Compare) > 0 {
			fields.Key, fields.End = string(t.Compare[0].Key), string(t.Compare[0].RangeEnd)
		} else if failure := txnOp(t.Failure); failure != nil {
			fields.Key, fields.End = failure.Key, failure.End
		}
	}
	fields.Condition = record.Number{Set: true, N: -1}
	for _, c := range t.Compare {
		if c.Target == pb.Compare_MOD {
			fields.Condition.N = c.GetModRevision()
			break
		}
	}
	return fields
}

// txnOp is the first write of these operations, or else the first read, or nil.
func txnOp(ops []*pb.RequestOp) *record.CallRequest {
	var read *record.CallRequest
	for _, op := range ops {
		if p := op.GetRequestPut(); p != nil {
			return &record.CallRequest{Op: record.CallPut, Key: string(p.Key)}
		}
		if d := op.GetRequestDeleteRange(); d != nil {
			return &record.CallRequest{Op: record.CallDelete, Key: string(d.Key), End: string(d.RangeEnd)}
		}
		if r := op.GetRequestRange(); r != nil && read == nil {
			read = &record.CallRequest{Op: record.CallRange, Key: string(r.Key), End: string(r.RangeEnd),
				Asked: r.Revision, Limit: r.Limit}
		}
	}
	return read
}

// addKeys counts keys and keeps the highest revision at which one of them changed.
func addKeys(a *record.CallAnswer, count int64, keys ...*mvccpb.KeyValue) {
	a.Count += count
	for _, kv := range keys {
		a.Newest = max(a.Newest, kv.GetModRevision())
	}
}

// answerFields reads an answer. accepted is false only for a Txn whose condition did not hold.
func answerFields(answer proto.Message) *record.CallAnswer {
	fields := &record.CallAnswer{Accepted: true}
	switch a := answer.(type) {
	case *pb.RangeResponse:
		fields.Revision = a.GetHeader().GetRevision()
		addKeys(fields, a.Count, a.Kvs...)
	case *pb.RangeStreamResponse:
		part := a.GetRangeResponse()
		fields.Revision = part.GetHeader().GetRevision()
		addKeys(fields, part.GetCount(), part.GetKvs()...)
	case *pb.PutResponse:
		fields.Revision = a.GetHeader().GetRevision()
		addKeys(fields, 0, a.PrevKv)
	case *pb.DeleteRangeResponse:
		fields.Revision = a.GetHeader().GetRevision()
		addKeys(fields, a.Deleted, a.PrevKvs...)
	case *pb.CompactionResponse:
		fields.Revision = a.GetHeader().GetRevision()
	case *pb.TxnResponse:
		fields.Revision, fields.Accepted = a.GetHeader().GetRevision(), a.Succeeded
		for _, op := range a.Responses {
			r, d := op.GetResponseRange(), op.GetResponseDeleteRange()
			addKeys(fields, r.GetCount()+d.GetDeleted(), append(r.GetKvs(), d.GetPrevKvs()...)...)
		}
	}
	return fields
}
