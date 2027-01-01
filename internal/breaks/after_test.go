package breaks

import (
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	mark   = "/registry/configmaps/default/go"
	markAt = 10 // the revision etcd gives the create of the mark
)

func marked(name, typ string, late time.Duration) *Break {
	return New(Flag{Name: name, Type: typ, Key: ghost, Late: late, After: mark})
}

func createOf(t testing.TB, key string) []byte { return write(t, key, onMod(key, 0)) }

func refusedAt(t testing.TB, rev int64) []byte {
	return marshalled(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: rev}})
}

// sendMark is a create of the mark that is on its way. Its answer is for the test to give.
func sendMark(t testing.TB, b *Break) Call {
	t.Helper()
	call := b.Call(methodTxn)
	if v := asks(t, call, t0, createOf(t, mark)); !untouched(v) {
		t.Fatalf("the create of the mark was touched: %+v", v)
	}
	return call
}

// arm creates the mark at markAt.
func arm(t testing.TB, b *Break) {
	t.Helper()
	answers(t, sendMark(t, b), t0, acceptedAt(t, markAt), nil)
}

func passes(t *testing.T, s *Stream, events ...*mvccpb.Event) {
	t.Helper()
	in := encode(t, events...)
	gives(t, s, ms(1), in, plain(0, in, ms(1)))
}

func hides(t *testing.T, s *Stream, e *mvccpb.Event) {
	t.Helper()
	if out, err := s.Step(ms(1), encode(t, e)); err != nil || len(out) != 0 {
		t.Fatalf("revision %d was not hidden: %+v %v", e.Kv.ModRevision, out, err)
	}
}

// A mark seen on a watch arms nothing: it has no order with the changes on another watch.
func TestAfterIsNotArmedByAWatch(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	s := b.NewStream()
	passes(t, s, created(mark, markAt))
	passes(t, s, updated(ghost, 12))
}

func TestAfterIsNotArmedByARefusedCreate(t *testing.T) {
	for name, c := range map[string]struct {
		answer  []byte
		refused error
	}{
		"condition failed": {refusedAt(t, markAt), nil},
		"an error":         {nil, status.Error(codes.Unavailable, "no leader")},
	} {
		t.Run(name, func(t *testing.T) {
			b := marked(record.FlagSkipChange, "UPDATE", 0)
			answers(t, sendMark(t, b), t0, c.answer, c.refused)
			passes(t, b.NewStream(), updated(ghost, 12))
			arm(t, b) // and a later one that is accepted does arm it
			hides(t, b.NewStream(), updated(ghost, 13))
		})
	}
}

// The mark may be deleted and created again. The first accepted create counts.
func TestAfterKeepsTheFirstAcceptedCreate(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	arm(t, b)
	answers(t, b.Call(methodTxn), t0, acceptedAt(t, 50), nil)
	second := sendMark(t, b)
	answers(t, second, t0, acceptedAt(t, 60), nil)
	hides(t, b.NewStream(), updated(ghost, 12))
}

func TestAfterRefusesWhatCouldNeverBeMeant(t *testing.T) {
	skip := Flag{Name: record.FlagSkipChange, Type: "UPDATE", Key: ghost}
	if f, err := WithAfter(skip, mark); err != nil || f.After != mark {
		t.Errorf("got %+v %v", f, err)
	}
	for name, c := range map[string]struct {
		flag Flag
		key  string
		says string
	}{
		"no key":          {skip, "", "starting with /"},
		"a TYPE:KEY":      {skip, "CREATE:" + mark, "starting with /"},
		"acts every time": {Flag{Name: record.FlagAnswerCompacted, Key: "/registry/"}, mark, "every time"},
	} {
		if _, err := WithAfter(c.flag, c.key); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// A flag of watches takes no part in other calls, and what cannot be read ends the run.
func TestAfterLooksAtTxnOnly(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	if c := b.Call(methodRange); c.Request != nil || c.Answer != nil {
		t.Error("skip-change has no say about a read")
	}
	if _, err := b.Call(methodTxn).Request(t0, []byte{0xff}); err == nil {
		t.Error("a Txn that cannot be read gave no error")
	}
	if _, err := sendMark(t, b).Answer(t0, []byte{0xff}, nil); err == nil {
		t.Error("an answer to the create that cannot be read gave no error")
	}
}

// Hiding an update is for -after only: without it the flag is refused, as it always was.
func TestHidingAnUpdateNeedsAfter(t *testing.T) {
	for value, alone := range map[string]bool{"UPDATE:" + ghost: false, "PUT:" + ghost: true, "DELETE:" + ghost: true} {
		flag, err := Parse(value, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := flag.Alone(); (err == nil) != alone {
			t.Errorf("%s alone: %v", value, err)
		}
		if _, err := WithAfter(flag, mark); err != nil {
			t.Errorf("%s with -after: %v", value, err)
		}
	}
}

// The API server writes many things while -after is on. Only an accepted create of KEY arms the
// flag, and only that one is waited for.
func TestAfterIsNotArmedByAnyOtherWrite(t *testing.T) {
	for name, request := range map[string][]byte{
		"a create of another key": createOf(t, keep),
		"an update of KEY":        write(t, mark, onMod(mark, 5)),
		"an update of another":    write(t, keep, onMod(keep, 5)),
	} {
		t.Run(name, func(t *testing.T) {
			b := marked(record.FlagSkipChange, "UPDATE", 0)
			b.lost.limit = time.Millisecond // a wait would end in an error
			s := b.NewStream()
			call := b.Call(methodTxn)
			asks(t, call, t0, request)
			passes(t, s, updated(ghost, 12)) // while it is on its way
			answers(t, call, t0, acceptedAt(t, markAt), nil)
			passes(t, s, updated(ghost, 13))
			arm(t, b)
			hides(t, s, updated(ghost, 14))
		})
	}
}
