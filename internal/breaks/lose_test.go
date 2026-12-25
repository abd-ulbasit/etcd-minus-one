package breaks

import (
	"errors"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func losing(late time.Duration) *Break { return flagged(record.FlagLoseWrite, "CREATE", late) }

func marshalled(t testing.TB, m proto.Message) []byte {
	t.Helper()
	out, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func acceptedAt(t testing.TB, rev int64) []byte {
	return marshalled(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: rev}, Succeeded: true})
}

// removedAt is etcd's answer to the delete of minus. was is where the removed key had last changed.
func removedAt(t testing.TB, rev, keys, was int64) [][]byte {
	said := &pb.DeleteRangeResponse{Header: &pb.ResponseHeader{Revision: rev}, Deleted: keys}
	if was != 0 {
		said.PrevKvs = []*mvccpb.KeyValue{{Key: []byte(ghost), ModRevision: was}}
	}
	return [][]byte{marshalled(t, said)}
}

// ownDelete wants the verdict to ask for one delete of exactly the key, and returns it.
func ownDelete(t *testing.T, v Verdict) Ask {
	t.Helper()
	if len(v.First) != 1 || v.Instead != nil || v.Bytes != nil || !v.Until.IsZero() {
		t.Fatalf("want one request of its own and nothing else: %+v", v)
	}
	a := v.First[0]
	want := marshalled(t, &pb.DeleteRangeRequest{Key: []byte(ghost), PrevKv: true})
	if a.Method != "/etcdserverpb.KV/DeleteRange" || string(a.Request) != string(want) || a.Check == nil {
		t.Fatalf("asks %s %x", a.Method, a.Request)
	}
	return a
}

// lost creates the key at revision 4 and has minus delete it at 5.
func lost(t *testing.T, b *Break) {
	t.Helper()
	call := b.Call(methodTxn)
	asks(t, call, t0, update(t, 0))
	v := answers(t, call, t0, acceptedAt(t, 4), nil)
	if err := ownDelete(t, v).Check(removedAt(t, 5, 1, 4), nil); err != nil {
		t.Fatal(err)
	}
}

// deleted is a delete event: it has no create revision.
func deleted(key string, rev int64) *mvccpb.Event {
	return &mvccpb.Event{Type: mvccpb.Event_DELETE, Kv: &mvccpb.KeyValue{Key: []byte(key), ModRevision: rev}}
}

// Every watch, also one opened long after, gets neither change and everything else.
func TestLoseHidesBothChangesFromEveryWatch(t *testing.T) {
	b := losing(0)
	lost(t, b)
	both := encode(t, updated(keep, 3), created(ghost, 4), updated(keep, 6), deleted(ghost, 5))
	for range 2 {
		s := b.NewStream()
		gives(t, s, ms(1), both, Out{Bytes: encode(t, updated(keep, 3), updated(keep, 6)), At: ms(1), Did: record.DidHid})
		if out, err := s.Step(ms(2), encode(t, created(ghost, 4), deleted(ghost, 5))); err != nil || len(out) != 0 {
			t.Errorf("a response of nothing else is not sent: %v %v", out, err)
		}
		// Later changes of the key, and another key at those revisions, pass.
		later := encode(t, created(ghost, 9), deleted(ghost, 10), created(keep, 4), deleted(keep, 5))
		gives(t, s, ms(3), later, plain(0, later, ms(3)))
	}
}

// Only the first create that etcd accepts is lost, and each is confirmed or refused as it was.
func TestLoseTakesTheFirstAcceptedCreate(t *testing.T) {
	b := losing(0)
	for name, request := range map[string][]byte{"an update": update(t, 3), "no condition": write(t, ghost)} {
		call := b.Call(methodTxn)
		asks(t, call, t0, request)
		if v := answers(t, call, t0, acceptedAt(t, 3), nil); !untouched(v) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	for name, answer := range map[string]struct {
		bytes   []byte
		refused error
	}{"etcd said no": {bytes: said(t, false)}, "the call failed": {refused: errors.New("gone")}} {
		call := b.Call(methodTxn)
		asks(t, call, t0, update(t, 0))
		if v := answers(t, call, t0, answer.bytes, answer.refused); !untouched(v) {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// None of them left the watches waiting.
	s, change := b.NewStream(), encode(t, updated(ghost, 3))
	gives(t, s, ms(1), change, plain(0, change, ms(1)))
	lost(t, b)
	call := b.Call(methodTxn)
	asks(t, call, t0, update(t, 0))
	if v := answers(t, call, t0, acceptedAt(t, 9), nil); !untouched(v) {
		t.Errorf("a second create: %+v", v)
	}
}

func TestLoseTwinHoldsTheConfirmationAndNothingElse(t *testing.T) {
	b := losing(2500 * time.Millisecond)
	if b.Watch != nil {
		t.Error("the twin has a say about watches")
	}
	call := b.Call(methodTxn)
	if v := asks(t, call, t0, update(t, 0)); !untouched(v) {
		t.Errorf("the request: %+v", v)
	}
	v := answers(t, call, ms(10), acceptedAt(t, 4), nil)
	if !v.Until.Equal(ms(2510)) || v.First != nil || v.Bytes != nil || v.Instead != nil {
		t.Errorf("the confirmation: %+v", v)
	}
	again := b.Call(methodTxn)
	asks(t, again, t0, update(t, 0))
	if v := answers(t, again, t0, acceptedAt(t, 9), nil); !untouched(v) {
		t.Errorf("a second create: %+v", v)
	}
}

func TestLoseRefusesAnyOtherWordAboutItsDelete(t *testing.T) {
	for name, c := range map[string]struct {
		answers [][]byte
		refused error
		says    string
	}{
		"no key removed":   {removedAt(t, 5, 0, 0), nil, "removed 0 keys"},
		"two keys removed": {removedAt(t, 5, 2, 4), nil, "removed 2 keys"},
		// A second client wrote between the create and the delete. Its change would be shown and the
		// delete behind it hidden: a watch would keep a key that is gone.
		"changed in between": {removedAt(t, 6, 1, 5), nil, "changed again, at revision 5"},
		"not said what was":  {removedAt(t, 5, 1, 0), nil, "does not say what it removed"},
		"refused":            {nil, errors.New("no"), "no"},
		"no answer":          {nil, nil, "0 answers"},
		"not readable":       {[][]byte{{0xff}}, nil, "decoding"},
	} {
		b := losing(0)
		call := b.Call(methodTxn)
		asks(t, call, t0, update(t, 0))
		err := ownDelete(t, answers(t, call, t0, acceptedAt(t, 4), nil)).Check(c.answers, c.refused)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := losing(0)
	call := b.Call(methodTxn)
	asks(t, call, t0, update(t, 0))
	if _, err := call.Answer(t0, []byte{0xff}, nil); err == nil {
		t.Error("an answer that cannot be decoded passed")
	}
	if _, err := b.Call(methodTxn).Request(t0, []byte{0xff}); err == nil {
		t.Error("a request that cannot be decoded passed")
	}
}

// A change of the key that is not known to be ours or not waits only so long.
func TestLoseEndsAtTheLimit(t *testing.T) {
	b := losing(0)
	if b.lost.limit != waitLimit {
		t.Errorf("waits %v", b.lost.limit)
	}
	b.lost.limit = time.Millisecond
	asks(t, b.Call(methodTxn), t0, update(t, 0))
	s := b.NewStream()
	// Other keys, and words without events, do not wait.
	for i, other := range [][]byte{encode(t, updated(keep, 3)), upToDate(t, 7)} {
		gives(t, s, ms(i), other, plain(0, other, ms(i)))
	}
	before := time.Now()
	_, err := s.Step(ms(9), encode(t, updated(keep, 3), created(ghost, 4)))
	if err == nil || !strings.Contains(err.Error(), "not known") || time.Since(before) < time.Millisecond {
		t.Errorf("after %v: %v", time.Since(before), err)
	}
}
