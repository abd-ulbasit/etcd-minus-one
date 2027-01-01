package minus

import (
	"io"
	"log"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// answersFromEtcd reads etcd's answers, decides about each and queues it. It never waits for a held one.
// A decision itself may wait, shortly, for -lose-write or -after (package breaks): the t_in behind it is
// then late.
func (s *stream) answersFromEtcd(queue chan<- message) {
	defer close(queue)
	var heldUntil time.Time // when the last of the held answers is due
	for pos := 1; ; pos++ {
		var response []byte
		err := s.etcd.RecvMsg(&response)
		// The header has to be set before the first answer is queued, or gRPC sends without it.
		if pos == 1 {
			header, headerErr := s.etcd.Header()
			if headerErr == nil && len(header) > 0 {
				if err := s.client.SetHeader(header); err != nil {
					s.etcdErr, s.endedAt, s.ended = err, time.Now(), err
					return
				}
			}
		}
		if err != nil {
			s.end(queue, pos, err)
			return
		}
		for _, m := range s.decide(pos, response) {
			// Late means this message and all behind it. Only a flag for watches says otherwise.
			if s.watch == nil && heldUntil.After(m.at) {
				m.at = heldUntil
			}
			if m.at.After(heldUntil) {
				heldUntil = m.at
			}
			s.enqueue(queue, m, heldUntil)
		}
	}
}

// enqueue queues an answer. With no room, a slow client makes etcd wait, as it would without minus.
// But if minus itself is holding, waiting would give later answers a t_in from after the release, and
// the log would blame etcd for a delay that minus made. That run is worth nothing.
func (s *stream) enqueue(queue chan<- message, m message, heldUntil time.Time) {
	select {
	case queue <- m:
	default:
		if time.Now().Before(heldUntil) {
			noRoom(s.id, cap(queue))
		}
		queue <- m
	}
}

func noRoom(stream, room int) {
	log.Fatalf("stream %d: no room for more than %d answers behind a held one", stream, room)
}

// decide asks the flag what becomes of an answer and of those it kept back, and returns what is now
// to leave. It is called by one goroutine per stream, in order, which package breaks relies on.
func (s *stream) decide(pos int, response []byte) []message {
	now := time.Now()
	side := responseSide
	if s.method == watchMethod {
		side = watchSide
	}
	m := s.messages.received(s.id, side, pos, now, response)
	m.method = s.method
	switch {
	case s.watch != nil:
		outs, err := s.watch(now, response)
		if err != nil {
			log.Fatalf("deciding about answer %d of stream %d: %v", pos, s.id, err) // a run with an unknown hole is worth nothing
		}
		return s.arrange(pos, m, outs)
	case s.call.Answer != nil:
		return []message{s.judgeAnswer(m)}
	}
	return []message{m}
}

// end notes how etcd ended the stream and lets the flag decide about a refusal.
func (s *stream) end(queue chan<- message, pos int, err error) {
	s.etcdErr, s.endedAt, s.ended = err, time.Now(), err
	s.letGo(queue)
	// A client that left ends the call to etcd with an error too. That is not etcd refusing.
	if err == io.EOF || s.call.Answer == nil || s.ctx.Err() != nil {
		return
	}
	s.judgeRefusal(queue, pos > 1)
}

// judgeAnswer applies the flag's verdict to an answer of a call.
func (s *stream) judgeAnswer(m message) message {
	v, err := s.call.Answer(m.arrived, m.in, nil)
	if err != nil {
		log.Fatalf("deciding about answer %d of stream %d: %v", m.line.Pos, s.id, err)
	}
	if v.Bytes != nil || v.Instead != nil {
		log.Fatalf("stream %d: the flag may not change an answer, only a request or a refusal", s.id)
	}
	s.mustBeShort(m.arrived, v.Until)
	s.askFirst(v.First, m.arrived)
	if v.Until.After(m.arrived) {
		m.at, m.did = v.Until, record.DidHeld
	}
	return m
}

// judgeRefusal applies the flag's verdict to a refusal: hold it, or ask again and pass that on.
func (s *stream) judgeRefusal(queue chan<- message, answered bool) {
	v, err := s.call.Answer(s.endedAt, nil, s.etcdErr)
	if err != nil {
		log.Fatalf("deciding about the refusal of stream %d: %v", s.id, err)
	}
	if v.Bytes != nil {
		log.Fatalf("stream %d: the flag may not change a refusal into bytes", s.id)
	}
	s.mustBeShort(s.endedAt, v.Until)
	s.askFirst(v.First, s.endedAt)
	if v.Until.After(s.endedAt) {
		s.endAt, s.endDid = v.Until, record.DidHeld
	}
	if v.Instead == nil {
		return
	}
	if answered {
		log.Fatalf("stream %d: cannot ask again, the client already has a part of the answer", s.id)
	}
	answers, refused := s.ask(*v.Instead, s.endedAt)
	s.ended, s.endDid = io.EOF, record.DidAnswered
	if refused != nil {
		s.ended = refused
	}
	for i, data := range answers {
		m := s.messages.received(s.id, responseSide, i+1, time.Now(), data)
		m.method = s.method
		if !s.endAt.IsZero() { // set only for a hold, which may be over by now
			m.at, m.did = s.endAt, record.DidHeld
		}
		s.enqueue(queue, m, s.endAt)
	}
}
