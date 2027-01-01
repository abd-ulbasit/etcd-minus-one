// Package breaks decides what happens to the messages between a client and etcd: to each watch
// response, what is cut out, moved or copied in it and when it may leave; to a call of the KV
// service, what is held, changed or asked besides.
//
// It exists so that the one broken promise is decided in one place, without a network, where
// every order of events can be tested. If it were wrong, a run would break something else
// than its flag says, or nothing at all, and the row in the table would be about our bug.
package breaks

import (
	"fmt"
	"strings"
	"sync"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// breakHold is how long the breaks that hold something keep it back: as long as the twins do
// (docs/milestones/2.md), so that break and twin differ only in what passes or changes.
const breakHold = 2 * time.Second

// Flag is one promise to break and where. Late > 0 makes it the legal twin.
type Flag struct {
	Name, Type, Key string // "skip-change", "DELETE", "/registry/configmaps/default/ghost"
	Late            time.Duration
	After           string // the flag ignores its target until this key was created, see after.go
}

// Parse reads the value of the skip-change flag, TYPE:KEY, and the delay of its twin. The type
// UPDATE is for -after only, see Alone.
func Parse(value string, late time.Duration) (Flag, error) {
	typ, key, _ := strings.Cut(value, ":")
	if _, known := mvccpb.Event_EventType_value[typ]; !known && typ != "UPDATE" || key == "" {
		return Flag{}, fmt.Errorf("reading the flag value %q: want PUT:key or DELETE:key", value)
	}
	return withDelay(Flag{Name: record.FlagSkipChange, Type: typ, Key: key}, late)
}

// parseAs reads TYPE:KEY for a flag that takes one type only. etcd calls both a create and an
// update PUT, so these two names are our own.
func parseAs(name, typ, value string, late time.Duration) (Flag, error) {
	got, key, _ := strings.Cut(value, ":")
	if got != typ || key == "" {
		return Flag{}, fmt.Errorf("reading the value %q of %s: want %s:key", value, name, typ)
	}
	return withDelay(Flag{Name: name, Type: typ, Key: key}, late)
}

func withDelay(f Flag, late time.Duration) (Flag, error) {
	if late < 0 {
		return Flag{}, fmt.Errorf("reading the delay %v: it cannot be negative", late)
	}
	f.Late = late
	return f, nil
}

// Out is what becomes of one watch response.
type Out struct {
	Bytes []byte    // nil: as it came
	At    time.Time // not before this. Of those waiting, the one with the earliest At leaves first.
	Did   string    // what the flag did to it, as the message log says it
	// Pos is for a response that an earlier Out kept back: the nth one given to this Step,
	// counted from 1. 0 is the one given now.
	Pos int
	// Keep says that the response given now stays until a later Out names it in Pos.
	Keep bool
}

// Step decides about the next response of one watch. No Out about that response means that
// nothing of it leaves.
type Step func(now time.Time, response []byte) ([]Out, error)

// Verdict is what becomes of one message of a call. The zero Verdict passes it on as it came. An
// answer never leaves ahead of one that came before it.
type Verdict struct {
	Bytes []byte // sent to etcd in place of the request. Never for an answer.
	// Until is when the request, the answer or the refusal may be passed on, at the earliest.
	Until time.Time
	First []Ask // asked of etcd, in this order, before it is passed on
	// Instead is for a refusal only: etcd is asked this, and the client gets what it answers.
	Instead *Ask
}

// Ask is a request that minus makes of etcd on its own.
type Ask struct {
	Method  string // of the KV service
	Request []byte
	// Check looks at what etcd said. An error ends the program. Without a Check any answer will
	// do, and a refusal of a First will not.
	Check func(answers [][]byte, refused error) error
}

// Call decides about one call of the KV service. A nil function leaves that side alone. The two
// run on different goroutines.
type Call struct {
	Request func(now time.Time, request []byte) (Verdict, error)
	// Answer is given each answer of etcd, or once, with no bytes, the error it refused with.
	Answer func(now time.Time, answer []byte, refused error) (Verdict, error)
}

// Compacted says that etcd refused because the history asked for is gone. The status code alone
// does not say it: etcd uses OutOfRange also for a revision that is not there yet.
func Compacted(err error) bool {
	said, gone := status.Convert(err), status.Convert(rpctypes.ErrGRPCCompacted)
	return err != nil && said.Code() == gone.Code() && said.Message() == gone.Message()
}

// Break is what one flag does, and the state its streams share: which change was picked, and
// when. If each stream picked its own, a watch that reconnects could get the change back.
type Break struct {
	Watch func() Step              // for one more Watch call. nil: watches are left alone
	Call  func(method string) Call // for one more call of the KV service. nil: left alone
	flag  Flag

	mu       sync.Mutex
	found    bool
	revision int64     // of the picked change, or for -stale-read the one before the update
	seen     time.Time // when it was first seen
	lost     lostWrite // for -lose-write
	marker   marker    // for -after
}

// New returns a break for one flag.
func New(f Flag) *Break {
	b := &Break{flag: f, lost: lostWrite{changed: make(chan struct{}), limit: waitLimit}}
	watch := func() Step { return b.NewStream().Step }
	switch f.Name {
	case record.FlagDropCondition:
		b.Call = b.dropCondition
	case record.FlagStaleRead:
		b.Call = b.staleRead
	case record.FlagAnswerCompacted:
		b.Call = b.answerCompacted
	case record.FlagLoseWrite:
		b.Call = b.loseWrite
		if f.Late == 0 { // the twin leaves the watches alone
			b.Watch = watch
		}
	default:
		b.Watch = watch
	}
	if f.After != "" {
		b.gate()
	}
	return b
}

// Late is the delay of the flag, 0 if it is not a twin.
func (b *Break) Late() time.Duration { return b.flag.Late }

// Stream is the state of one Watch call. All but b is guarded by b.mu.
type Stream struct {
	b     *Break
	last  time.Time // At of the latest message that waits its turn
	given int       // how many responses Step was given
	queue []kept    // what the swap keeps back, in the order it is to leave
}

// NewStream returns the state for one more Watch call.
func (b *Break) NewStream() *Stream { return &Stream{b: b} }

// Step decides about one response from etcd. No message back means that all its events
// were hidden: an empty response would tell the watcher that it is up to date.
func (s *Stream) Step(now time.Time, response []byte) ([]Out, error) {
	var decoded pb.WatchResponse
	if err := proto.Unmarshal(response, &decoded); err != nil {
		return nil, fmt.Errorf("decoding a watch response of %d bytes: %w", len(response), err)
	}
	// One revision could then be spread over several messages, which we have not tested.
	if decoded.Fragment {
		return nil, fmt.Errorf("deciding about watch %d, revision %d, %d events: it is a fragment",
			decoded.WatchId, decoded.GetHeader().GetRevision(), len(decoded.Events))
	}

	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.given++
	// Its change is picked by the call that writes it, not by the first watch that sees it.
	if s.b.flag.Name == record.FlagLoseWrite {
		return s.hideLost(now, response, decoded.Events)
	}
	if err := s.b.awaitMarker(decoded.Events); err != nil {
		return nil, err
	}
	matched, count := s.b.match(now, decoded.Events)
	// The twin is the same for every flag: the change and what is behind it are late.
	if s.b.flag.Late > 0 {
		return []Out{s.hold(now, response, s.b.flag.Late, count > 0)}, nil
	}
	switch s.b.flag.Name {
	case record.FlagSwapChange:
		return s.swap(now, response, &decoded)
	case record.FlagDoubleChange:
		return s.double(now, response, matched, count)
	case record.FlagEarlyProgress:
		return []Out{s.early(now, response, &decoded, count > 0)}, nil
	}
	return s.skip(now, response, matched, count)
}

// skip hides the picked change. A response with nothing else in it is not sent at all.
func (s *Stream) skip(now time.Time, response []byte, matched []bool, count int) ([]Out, error) {
	if count == 0 {
		return []Out{s.send(now, response, "")}, nil
	}
	if count == len(matched) {
		return nil, nil
	}
	rest, err := cut(response, matched)
	if err != nil {
		return nil, fmt.Errorf("cutting %d events out of a watch response: %w", count, err)
	}
	return []Out{s.send(now, rest, "hid")}, nil
}

// match says which events are the picked change, and picks it on the first one that fits.
func (b *Break) match(now time.Time, events []*mvccpb.Event) (matched []bool, count int) {
	matched = make([]bool, len(events))
	for i, e := range events {
		sameKey := string(e.GetKv().GetKey()) == b.flag.Key
		if !b.found && sameKey && is(e, b.flag.Type) && b.past(e.GetKv().GetModRevision()) {
			b.found, b.revision, b.seen = true, e.GetKv().GetModRevision(), now
		}
		if b.found && sameKey && e.GetKv().GetModRevision() == b.revision {
			matched[i] = true
			count++
		}
	}
	return matched, count
}

// is says that the event is of the type the flag names. A put makes a key when it was created at
// the revision of the put, and updates it otherwise.
func is(e *mvccpb.Event, typ string) bool {
	made := e.GetKv().GetCreateRevision() == e.GetKv().GetModRevision()
	switch typ {
	case "CREATE":
		return e.GetType() == mvccpb.Event_PUT && made
	case "UPDATE":
		return e.GetType() == mvccpb.Event_PUT && !made
	}
	return e.GetType().String() == typ
}

// hold is the twin: the picked change leaves no earlier than late after it was first seen.
func (s *Stream) hold(now time.Time, response []byte, late time.Duration, hasChange bool) Out {
	due := s.b.seen.Add(late)
	if !hasChange || !due.After(now) {
		return s.send(now, response, "")
	}
	return s.send(due, response, record.DidHeld)
}

// send keeps the order of a stream: nothing leaves before what came before it.
func (s *Stream) send(at time.Time, response []byte, did string) Out {
	if s.last.After(at) {
		at = s.last
	}
	s.last = at
	return Out{Bytes: response, At: at, Did: did}
}
