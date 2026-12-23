package minus

import (
	"context"
	"errors"
	"io"
	"log"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
)

const watchMethod = "/etcdserverpb.Watch/Watch"

// queued is how many answers of one stream may wait to be sent. Behind a held message etcd is still
// read. If more than this pile up there, minus stops: see enqueue.
const queued = 1024

// stream is one call on its way through.
type stream struct {
	*proxy
	id     int
	method string
	client grpc.ServerStream
	etcd   grpc.ClientStream
	watch  *breaks.Stream // the flag's state for this call, nil if it has none
	ended  error          // how etcd ended the stream, set before the queue is closed

	sending sync.Mutex // held while a request goes to etcd and into the log
	over    bool       // no request is sent or logged any more: the close line comes next
}

// relay copies both directions until the stream ends, and returns how it ended.
func (p *proxy) relay(s *stream) error {
	md, _ := metadata.FromIncomingContext(s.client.Context())
	ctx, cancel := context.WithCancel(metadata.NewOutgoingContext(s.client.Context(), md.Copy()))
	defer cancel()
	etcd, err := p.etcd.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}, s.method)
	if err != nil {
		return err
	}
	s.etcd = etcd
	if p.breaker != nil && s.method == watchMethod {
		s.watch = p.breaker.NewStream()
	}

	queue := make(chan message, queued)
	go s.requestsToEtcd(cancel)
	go s.answersFromEtcd(queue)
	err = s.answersToClient(queue)

	cancel() // ends the call to etcd, which stops both goroutines from waiting on it
	for m := range queue {
		s.messages.write(m, false) // received, but the stream was over before its turn
	}
	s.sending.Lock()
	s.over = true
	s.sending.Unlock()
	if err != nil {
		return err
	}
	s.client.SetTrailer(etcd.Trailer())
	if errors.Is(s.ended, io.EOF) {
		return nil
	}
	return s.ended // the status etcd sent, passed on as it is
}

// requestsToEtcd copies what the client sends to etcd until the client is done.
func (s *stream) requestsToEtcd(cancel func()) {
	for pos := 1; ; pos++ {
		var request []byte
		if err := s.client.RecvMsg(&request); err != nil {
			if !errors.Is(err, io.EOF) || s.etcd.CloseSend() != nil {
				cancel()
			}
			return
		}
		m := s.messages.received(s.id, requestSide, pos, time.Now(), request)
		if err := s.shapeOf(s.method, request); err != nil {
			log.Fatalf("writing the request log: %v", err) // a log with holes is worse than none
		}
		if !s.sendRequest(m) {
			return // the receiving side reports why
		}
	}
}

func (s *stream) sendRequest(m message) bool {
	s.sending.Lock()
	defer s.sending.Unlock()
	if s.over {
		return false
	}
	err := s.etcd.SendMsg(&m.out)
	s.messages.write(m, err == nil) // after SendMsg: nothing is logged as sent before gRPC has it
	return err == nil
}

// answersFromEtcd reads etcd's answers, decides about each and queues it. It never waits for a held one.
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
					s.ended = err
					return
				}
			}
		}
		if err != nil {
			s.ended = err
			return
		}
		m := s.decide(pos, response)
		if m.at.After(heldUntil) {
			heldUntil = m.at
		}
		s.enqueue(queue, m, heldUntil)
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
			log.Fatalf("stream %d: no room for more than %d answers behind a held one", s.id, cap(queue))
		}
		queue <- m
	}
}

// decide asks the flag, if there is one and this is a watch, what becomes of an answer and when.
// It is called by one goroutine per stream, in order, which package breaks relies on.
func (s *stream) decide(pos int, response []byte) message {
	now := time.Now()
	side := responseSide
	if s.method == watchMethod {
		side = watchSide
	}
	m := s.messages.received(s.id, side, pos, now, response)
	if s.watch == nil {
		return m
	}
	outs, err := s.watch.Step(now, response)
	if err != nil {
		log.Fatalf("deciding about answer %d of stream %d: %v", pos, s.id, err) // a run with an unknown hole is worth nothing
	}
	return m.decided(outs)
}

// answersToClient passes the answers on in the order they came, each not before its time.
func (s *stream) answersToClient(queue <-chan message) error {
	for m := range queue {
		if m.hidden {
			s.messages.write(m, false)
			continue
		}
		err := s.sendWhenDue(m)
		s.messages.write(m, err == nil)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *stream) sendWhenDue(m message) error {
	if wait := time.Until(m.at); wait > 0 {
		select {
		case <-time.After(wait):
		case <-s.client.Context().Done():
			return status.FromContextError(s.client.Context().Err()).Err()
		}
	}
	return s.client.SendMsg(&m.out)
}
