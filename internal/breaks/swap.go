package breaks

import (
	"fmt"
	"slices"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// ParseSwap reads the value of -swap-change, UPDATE:KEY.
func ParseSwap(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagSwapChange, "UPDATE", value, late)
}

// kept is a response of a stream that the swap has not let go yet.
type kept struct {
	pos   int // of the response, as Step was given it
	watch int64
	waits bool // it has the change, and the watch has not been sent the next one
	bytes []byte
	did   string
	// Where the change is in it, if it waits: event at, counted from 0, of events.
	at, events int
}

// swap sends each watch the next change of the key before the picked one. The response with
// the next change goes right before the one with the picked change, and everything else stays
// in line: nothing leaves past a response that still waits.
//
// Responses move whole. So between two of them the change has to be the first event of its
// response and the next one alone in its own, or other events would move too.
func (s *Stream) swap(now time.Time, response []byte, decoded *pb.WatchResponse) ([]Out, error) {
	change := slices.IndexFunc(decoded.Events, s.b.isChange)
	next := slices.IndexFunc(decoded.Events, s.b.isNext)
	waiting := slices.IndexFunc(s.queue, func(k kept) bool { return k.waits && k.watch == decoded.WatchId })
	given := kept{pos: s.given, watch: decoded.WatchId, bytes: response}
	place := len(s.queue)
	switch {
	case change >= 0 && next >= 0:
		var err error
		if given.bytes, err = exchange(response, change, next); err != nil {
			return nil, fmt.Errorf("swapping events %d and %d of a watch response: %w", change, next, err)
		}
		given.did = record.DidSwapped
	case change >= 0:
		given.waits, given.at, given.events = true, change, len(decoded.Events)
	case waiting >= 0 && next >= 0:
		// The judge would refuse the run. Ending it here says why.
		if k := s.queue[waiting]; k.at > 0 || len(decoded.Events) > 1 {
			return nil, fmt.Errorf("swapping on watch %d would move other events too: the change at revision %d "+
				"is event %d of %d in one response, the next one at revision %d event %d of %d in a later one",
				decoded.WatchId, s.b.revision, k.at+1, k.events,
				decoded.Events[next].GetKv().GetModRevision(), next+1, len(decoded.Events))
		}
		given.did, place = record.DidSwapped, waiting
		s.queue[waiting].waits, s.queue[waiting].did = false, record.DidSwapped
	case waiting >= 0 && decoded.Canceled:
		s.queue[waiting].waits = false // no next change will come, so it leaves as it is
	}
	s.queue = slices.Insert(s.queue, place, given)
	return s.drain(now), nil
}

// drain lets go of everything up to the first response that still waits.
func (s *Stream) drain(now time.Time) (outs []Out) {
	for len(s.queue) > 0 && !s.queue[0].waits {
		k := s.queue[0]
		s.queue = s.queue[1:]
		out := s.send(now, k.bytes, k.did)
		if k.pos != s.given {
			out.Pos = k.pos
		}
		outs = append(outs, out)
	}
	if slices.ContainsFunc(s.queue, func(k kept) bool { return k.pos == s.given }) {
		outs = append(outs, Out{Keep: true})
	}
	return outs
}

func (b *Break) isChange(e *mvccpb.Event) bool {
	return b.found && string(e.GetKv().GetKey()) == b.flag.Key && e.GetKv().GetModRevision() == b.revision
}

// isNext says that the event is a later change of the key. A watch is sent changes in order,
// so the first it gets is the next one.
func (b *Break) isNext(e *mvccpb.Event) bool {
	return b.found && string(e.GetKv().GetKey()) == b.flag.Key && e.GetKv().GetModRevision() > b.revision
}

// exchange returns response with its events i and j in each other's place.
func exchange(response []byte, i, j int) ([]byte, error) {
	fields, events, err := split(response, eventsField)
	if err != nil {
		return nil, err
	}
	a, b := events[i], events[j]
	fields[a], fields[b] = fields[b], fields[a]
	return slices.Concat(fields...), nil
}
