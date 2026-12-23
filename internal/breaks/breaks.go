// Package breaks decides what happens to each watch response that etcd sends: which change
// is cut out of it, and when it may leave.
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
	"google.golang.org/protobuf/proto"
)

// Flag is one promise to break and where. Late > 0 makes it the legal twin.
type Flag struct {
	Name, Type, Key string // "skip-change", "DELETE", "/registry/configmaps/default/ghost"
	Late            time.Duration
}

// Parse reads the value of the skip-change flag, TYPE:KEY, and the delay of its twin.
func Parse(value string, late time.Duration) (Flag, error) {
	typ, key, _ := strings.Cut(value, ":")
	if _, known := mvccpb.Event_EventType_value[typ]; !known || key == "" {
		return Flag{}, fmt.Errorf("reading the flag value %q: want PUT:key or DELETE:key", value)
	}
	if late < 0 {
		return Flag{}, fmt.Errorf("reading the delay %v: it cannot be negative", late)
	}
	return Flag{Name: "skip-change", Type: typ, Key: key, Late: late}, nil
}

// Out is one message to send.
type Out struct {
	Bytes []byte
	At    time.Time // not before this
	Did   string    // what the flag did to it: "", "hid" or "held"
}

// Break is the state shared by all streams: which change was picked, and when.
// If each stream picked its own, a watch that reconnects could get the change back.
type Break struct {
	flag Flag

	mu       sync.Mutex
	found    bool
	revision int64     // of the picked change
	seen     time.Time // when it was first seen
}

// New returns a break for one flag.
func New(f Flag) *Break { return &Break{flag: f} }

// Stream is the state of one Watch call.
type Stream struct {
	b    *Break
	last time.Time // At of the latest message, guarded by b.mu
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
	matched, count := s.b.match(now, decoded.Events)
	if s.b.flag.Late > 0 {
		return []Out{s.hold(now, response, count > 0)}, nil
	}
	if count == 0 {
		return []Out{s.send(now, response, "")}, nil
	}
	if count == len(decoded.Events) {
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
		if !b.found && sameKey && e.GetType().String() == b.flag.Type {
			b.found, b.revision, b.seen = true, e.GetKv().GetModRevision(), now
		}
		if b.found && sameKey && e.GetKv().GetModRevision() == b.revision {
			matched[i] = true
			count++
		}
	}
	return matched, count
}

// hold is the twin: the picked change leaves no earlier than Late after it was first seen.
func (s *Stream) hold(now time.Time, response []byte, hasChange bool) Out {
	due := s.b.seen.Add(s.b.flag.Late)
	if !hasChange || !due.After(now) {
		return s.send(now, response, "")
	}
	return s.send(due, response, "held")
}

// send keeps the order of a stream: nothing leaves before what came before it.
func (s *Stream) send(at time.Time, response []byte, did string) Out {
	if s.last.After(at) {
		at = s.last
	}
	s.last = at
	return Out{Bytes: response, At: at, Did: did}
}
