package minus

import (
	"bytes"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// kept is an answer the flag keeps back, and the timer that ends the program if it stays too long.
type kept struct {
	m     message
	timer *time.Timer
}

// arrange applies what the flag said about an answer of a watch and returns what is to leave now,
// or at its time. Every answer leaves once at most: one line of the log is one message.
func (s *stream) arrange(pos int, m message, outs []breaks.Out) (leaving []message) {
	decided := false
	for _, o := range outs {
		if o.Pos != 0 && o.Pos != pos {
			leaving = append(leaving, s.release(o))
			continue
		}
		if decided {
			log.Fatalf("stream %d: the flag decided about answer %d twice", s.id, pos)
		}
		decided = true
		if o.Keep {
			s.keep(pos, m)
			continue
		}
		s.check(m, o)
		leaving = append(leaving, m.decided([]breaks.Out{o}))
	}
	if !decided {
		leaving = append(leaving, m.decided(nil))
	}
	return leaving
}

// check stops a verdict that would make the log say something else than what happens, or that
// holds an answer too long.
func (s *stream) check(m message, o breaks.Out) {
	s.mustBeShort(m.arrived, o.At)
	switch {
	case o.Did == record.DidNothing && o.Bytes != nil && !bytes.Equal(o.Bytes, m.in):
		log.Fatalf("stream %d, answer %d: the flag changed the bytes and did not say so", s.id, m.line.Pos)
	case o.Did == record.DidHeld && !o.At.After(m.arrived):
		log.Fatalf("stream %d, answer %d: the flag says held and does not hold it", s.id, m.line.Pos)
	}
}

func (s *stream) keep(pos int, m message) {
	if s.kept == nil {
		s.kept = map[int]kept{}
	}
	id, limit := s.id, s.limit
	s.kept[pos] = kept{m: m, timer: time.AfterFunc(time.Until(m.arrived.Add(limit)), func() {
		log.Fatalf("stream %d: answer %d was kept back for more than %v", id, pos, limit)
	})}
}

// release takes back an answer that was kept, to leave as o says.
func (s *stream) release(o breaks.Out) message {
	k, ok := s.kept[o.Pos]
	if !ok || o.Keep {
		log.Fatalf("stream %d: the flag names answer %d, which it does not keep back", s.id, o.Pos)
	}
	k.timer.Stop()
	delete(s.kept, o.Pos)
	// It waited, whatever else happened to it: the log must not say that nothing did.
	if o.Did == record.DidNothing {
		o.Did = record.DidHeld
	}
	s.check(k.m, o)
	return k.m.decided([]breaks.Out{o})
}

// letGo queues what is still kept when the stream is over, so that it is logged as never sent.
func (s *stream) letGo(queue chan<- message) {
	for _, pos := range slices.Sorted(maps.Keys(s.kept)) {
		k := s.kept[pos]
		k.timer.Stop()
		k.m.lost, k.m.did = true, record.DidHeld
		queue <- k.m
	}
	clear(s.kept)
}
