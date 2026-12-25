package breaks

import (
	"bytes"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const ghost = "/registry/configmaps/default/ghost"

var t0 = time.Unix(1000, 0)

func event(typ mvccpb.Event_EventType, key string, rev int64) *mvccpb.Event {
	return &mvccpb.Event{Type: typ, Kv: &mvccpb.KeyValue{Key: []byte(key), ModRevision: rev}}
}

func del(rev int64) *mvccpb.Event { return event(mvccpb.Event_DELETE, ghost, rev) }

func put(key string, rev int64) *mvccpb.Event { return event(mvccpb.Event_PUT, key, rev) }

// unknown is a field that our version of etcd's messages does not have.
func unknown(text string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, 99, protowire.BytesType), text)
}

// encode builds a response by hand: header, an unknown field, each event with its own
// unknown field, and one more unknown field. So a test knows every byte it should get back.
func encode(t testing.TB, events ...*mvccpb.Event) []byte { return encodeFor(t, 7, events...) }

// encodeFor is encode for a watch of the test's choice.
func encodeFor(t testing.TB, watch int64, events ...*mvccpb.Event) []byte {
	t.Helper()
	out, err := proto.Marshal(&pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 100}, WatchId: watch})
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, unknown("before")...)
	// The number of the events field with another type is unknown to the decoder too.
	out = protowire.AppendVarint(protowire.AppendTag(out, 11, protowire.VarintType), 1)
	for _, e := range events {
		data, err := proto.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, unknown("inside")...)
		out = protowire.AppendBytes(protowire.AppendTag(out, 11, protowire.BytesType), data)
	}
	return append(out, unknown("after")...)
}

func newBreak(late time.Duration) *Break {
	return New(Flag{Name: "skip-change", Type: "DELETE", Key: ghost, Late: late})
}

// step runs one Step and checks the single message, or none when want is nil.
func step(t *testing.T, s *Stream, now time.Time, in, want []byte, at time.Time, did string) {
	t.Helper()
	out, err := s.Step(now, in)
	if err != nil {
		t.Fatal(err)
	}
	if want == nil {
		if len(out) != 0 {
			t.Fatalf("got %d messages, want none", len(out))
		}
		return
	}
	if len(out) != 1 {
		t.Fatalf("got %d messages, want one", len(out))
	}
	if !bytes.Equal(out[0].Bytes, want) {
		t.Errorf("bytes\n got %q\nwant %q", out[0].Bytes, want)
	}
	if !out[0].At.Equal(at) || out[0].Did != did {
		t.Errorf("got at %v did %q, want at %v did %q", out[0].At.Sub(t0), out[0].Did, at.Sub(t0), did)
	}
}

func TestParse(t *testing.T) {
	got, err := Parse("DELETE:"+ghost, 2*time.Second)
	want := Flag{Name: "skip-change", Type: "DELETE", Key: ghost, Late: 2 * time.Second}
	if err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := Parse("PUT:a:b", 0); err != nil || got.Key != "a:b" {
		t.Fatalf("a key with a colon: got %+v, %v", got, err)
	}
	for _, value := range []string{"", "DELETE", "DELETE:", ":k", "delete:k", "REMOVE:k"} {
		if _, err := Parse(value, 0); err == nil {
			t.Errorf("Parse(%q) gave no error", value)
		}
	}
	if _, err := Parse("DELETE:k", -time.Second); err == nil {
		t.Error("a negative delay gave no error")
	}
}

func TestOnlyTheExactTypeAndKeyMatch(t *testing.T) {
	s := newBreak(0).NewStream()
	in := encode(t, put(ghost, 1), event(mvccpb.Event_DELETE, ghost+"-2", 2),
		event(mvccpb.Event_DELETE, ghost[:len(ghost)-1], 3))
	step(t, s, t0, in, in, t0, "")
}

func TestOnlyTheFirstRevisionIsHidden(t *testing.T) {
	s := newBreak(0).NewStream()
	step(t, s, t0, encode(t, del(5), put("k", 6)), encode(t, put("k", 6)), t0, "hid")
	// An hour on, so a pick that wears off would show.
	later := encode(t, put(ghost, 7), del(8))
	step(t, s, t0.Add(time.Hour), later, later, t0.Add(time.Hour), "")

	twin := newBreak(2 * time.Second).NewStream()
	first := encode(t, del(5))
	step(t, twin, t0, first, first, t0.Add(2*time.Second), "held")
	step(t, twin, t0.Add(time.Hour), later, later, t0.Add(time.Hour), "")
}

func TestHiddenFromEveryStreamForGood(t *testing.T) {
	b := newBreak(0)
	step(t, b.NewStream(), t0, encode(t, del(5)), nil, t0, "")
	// A watch that reconnects an hour later from an old revision does not get it either.
	in := encode(t, put("k", 4), del(5), put("k", 6))
	step(t, b.NewStream(), t0.Add(time.Hour), in, encode(t, put("k", 4), put("k", 6)), t0.Add(time.Hour), "hid")
}

func TestResponsesWithoutTheChangeAreUntouched(t *testing.T) {
	s := newBreak(0).NewStream()
	step(t, s, t0, encode(t, del(5)), nil, t0, "")
	empty := encode(t) // a progress message has no events, and must still go out
	step(t, s, t0, empty, empty, t0, "")
}

func TestTwinHoldsUntilFirstSeenPlusLate(t *testing.T) {
	b := newBreak(2 * time.Second)
	in := encode(t, del(5))
	due := t0.Add(2 * time.Second)
	step(t, b.NewStream(), t0, in, in, due, "held")
	step(t, b.NewStream(), t0.Add(time.Second), in, in, due, "held")
	step(t, b.NewStream(), t0.Add(9*time.Second), in, in, t0.Add(9*time.Second), "")
}

func TestWhatComesBehindAHeldMessageWaits(t *testing.T) {
	b := newBreak(2 * time.Second)
	s, other := b.NewStream(), b.NewStream()
	due := t0.Add(2 * time.Second)
	step(t, s, t0, encode(t, del(5)), encode(t, del(5)), due, "held")
	next := encode(t, put("k", 6))
	step(t, s, t0.Add(time.Second), next, next, due, "")
	step(t, other, t0.Add(time.Second), next, next, t0.Add(time.Second), "")
	step(t, s, t0.Add(3*time.Second), next, next, t0.Add(3*time.Second), "")
	// The clock of a caller may be read before an earlier call's. At still never goes back.
	step(t, s, t0, next, next, t0.Add(3*time.Second), "")
}

func TestRefusesWhatItCannotJudge(t *testing.T) {
	fragment, err := proto.Marshal(&pb.WatchResponse{Fragment: true, Events: []*mvccpb.Event{del(5)}})
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string][]byte{"not a message": {0xff, 0xff}, "a fragment": fragment} {
		b := newBreak(0)
		if out, err := b.NewStream().Step(t0, in); err == nil || out != nil {
			t.Errorf("%s: got %v, %v", name, out, err)
		}
		// A refused response must not fix the revision.
		step(t, b.NewStream(), t0, encode(t, del(9)), nil, t0, "")
	}
}

// minus stops on this error, so it has to say which response it was.
func TestFragmentErrorNamesTheResponse(t *testing.T) {
	in, err := proto.Marshal(&pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 100}, WatchId: 7,
		Fragment: true, Events: []*mvccpb.Event{del(5), put("k", 5)}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = newBreak(0).NewStream().Step(t0, in)
	want := "watch 7, revision 100, 2 events: it is a fragment"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want an error with %q", err, want)
	}
}

func TestCutRefusesBrokenBytes(t *testing.T) {
	for _, in := range [][]byte{{0xff}, {0x0a, 0x05}} {
		if _, err := cut(in, nil); err == nil {
			t.Errorf("cut(%x) gave no error", in)
		}
	}
}
