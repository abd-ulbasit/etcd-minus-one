package breaks

import (
	"bytes"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func stale(late time.Duration) *Break { return flagged(record.FlagStaleRead, "UPDATE", late) }

func said(t testing.TB, succeeded bool) []byte {
	return marshaled(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: 9}, Succeeded: succeeded})
}

// get is a read of the newest ghost, with a limit as the API server sets it, and an unknown field.
func get(t testing.TB) []byte {
	return append(marshaled(t, &pb.RangeRequest{Key: []byte(ghost), Limit: 1}), unknown("kept")...)
}

// atRevision is the request with the asked revision, field 4, added at its end.
func atRevision(request []byte, revision int64) []byte {
	tag := protowire.AppendTag(slices.Clone(request), 4, protowire.VarintType)
	return protowire.AppendVarint(tag, uint64(revision))
}

// writes runs one Txn call from its request to what etcd said.
func writes(t testing.TB, b *Break, request []byte, answer []byte, refused error) {
	t.Helper()
	call := b.Call(methodTxn)
	sent, got := asks(t, call, t0, request), answers(t, call, t0, answer, refused)
	if !untouched(sent) || !untouched(got) {
		t.Fatalf("the write was touched: %+v %+v", sent, got)
	}
}

// reads runs the request of one Range call.
func reads(t testing.TB, b *Break, request []byte) (Call, Verdict) {
	t.Helper()
	call := b.Call(methodRange)
	return call, asks(t, call, t0, request)
}

func TestStaleAsksTheFirstReadAfterTheUpdateAtTheRevisionBefore(t *testing.T) {
	b := stale(0)
	writes(t, b, update(t, 7), said(t, true), nil)
	call, v := reads(t, b, get(t))
	if want := atRevision(get(t), 7); !bytes.Equal(v.Bytes, want) || !v.Until.IsZero() {
		t.Errorf("sent %x until %v, want %x", v.Bytes, v.Until, want)
	}
	// Read back with etcd's own message: a wrong field number would set the limit instead.
	var asked pb.RangeRequest
	if err := proto.Unmarshal(v.Bytes, &asked); err != nil || asked.Revision != 7 || asked.Limit != 1 {
		t.Errorf("etcd reads %+v: %v", &asked, err)
	}
	if v := answers(t, call, ms(1), []byte{}, nil); !untouched(v) {
		t.Errorf("the answer of the break: %+v", v)
	}
	// One read only.
	if _, v := reads(t, b, get(t)); !untouched(v) {
		t.Errorf("a second read: %+v", v)
	}
}

// A read is left alone until etcd accepted an update and said so.
func TestStaleIsArmedOnlyByAnAcceptedUpdate(t *testing.T) {
	b := stale(0)
	before := func(what string) {
		t.Helper()
		if _, v := reads(t, b, get(t)); !untouched(v) {
			t.Errorf("a read after %s: %+v", what, v)
		}
	}
	before("nothing")
	writes(t, b, update(t, 3), said(t, false), nil)
	before("a refused update")
	writes(t, b, update(t, 4), nil, rpctypes.ErrGRPCNoSpace)
	before("an update that failed")
	for name, request := range notUpdates(t) {
		writes(t, b, request, said(t, true), nil)
		before(name)
	}
	onItsWay := b.Call(methodTxn)
	asks(t, onItsWay, t0, update(t, 5))
	before("an update that etcd has not answered")
	early, v := reads(t, b, get(t))
	answers(t, onItsWay, t0, said(t, true), nil)
	if !untouched(v) || !untouched(answers(t, early, t0, []byte{}, nil)) {
		t.Errorf("the read that began before the update was confirmed: %+v", v)
	}
	// A later update does not move the revision: it is the one before the first.
	writes(t, b, update(t, 8), said(t, true), nil)
	if _, v := reads(t, b, get(t)); !bytes.Equal(v.Bytes, atRevision(get(t), 5)) {
		t.Errorf("sent %x", v.Bytes)
	}
}

func TestStaleLeavesOtherReadsAlone(t *testing.T) {
	b := stale(0)
	writes(t, b, update(t, 7), said(t, true), nil)
	for name, r := range map[string]*pb.RangeRequest{
		"a list":                 {Key: []byte(ghost), RangeEnd: []byte(ghost + "z")},
		"another key":            {Key: []byte(keep)},
		"a read at a revision":   {Key: []byte(ghost), Revision: 9},
		"a count of the one key": {Key: []byte(ghost), CountOnly: true},
		// etcd may answer such a read with old data anyway, so showing it old data breaks nothing.
		"a serializable read": {Key: []byte(ghost), Serializable: true},
	} {
		if _, v := reads(t, b, marshaled(t, r)); !untouched(v) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	if list := b.Call("/etcdserverpb.KV/RangeStream"); list.Request != nil || list.Answer != nil || b.Watch != nil {
		t.Error("the flag has a say about lists in parts or watches")
	}
	if _, v := reads(t, b, get(t)); v.Bytes == nil {
		t.Errorf("the get after them passed: %+v", v)
	}
}

func TestStaleTwinHoldsTheAnswerOfThatReadOnly(t *testing.T) {
	b := stale(2500 * time.Millisecond)
	early, _ := reads(t, b, get(t))
	writes(t, b, update(t, 7), said(t, true), nil)
	picked, v := reads(t, b, get(t))
	if !untouched(v) {
		t.Errorf("the request of the twin: %+v", v)
	}
	later, v := reads(t, b, get(t))
	if !untouched(v) {
		t.Errorf("a second read: %+v", v)
	}
	if v := answers(t, picked, ms(10), []byte{}, nil); v.Bytes != nil || !v.Until.Equal(ms(2510)) {
		t.Errorf("until %v: %+v", v.Until.Sub(t0), v)
	}
	for name, call := range map[string]Call{"the one before": early, "the one after": later} {
		if v := answers(t, call, ms(10), []byte{}, nil); !untouched(v) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// A refusal is not an answer to hold: the judge wants the call to end OK.
	if v := answers(t, picked, ms(10), nil, rpctypes.ErrGRPCCompacted); !untouched(v) {
		t.Errorf("a refusal: %+v", v)
	}
}
