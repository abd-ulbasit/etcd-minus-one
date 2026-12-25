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
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const watchMethod = "/etcdserverpb.Watch/Watch"

var bothWaysDesc = &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}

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
	ctx    context.Context // of the call to etcd, done once the stream is over
	watch  breaks.Step     // the flag's decisions about this watch, nil if it has none
	call   breaks.Call     // and about this call of the KV service

	// What follows is about the answers. answersFromEtcd sets it before it closes the queue.
	kept    map[int]kept // answers the flag keeps back, by pos
	etcdErr error        // how etcd ended the stream
	endedAt time.Time    // and when
	ended   error        // how the client is told it ended
	endAt   time.Time    // not before this
	endDid  string       // what the flag did to the end

	sending sync.Mutex // held while a request goes to etcd and into the log
	over    bool       // no request is sent or logged any more: the close line comes next
}

// relay copies both directions until the stream ends, and returns how it ended.
func (p *proxy) relay(s *stream) error {
	md, _ := metadata.FromIncomingContext(s.client.Context())
	ctx, cancel := context.WithCancel(metadata.NewOutgoingContext(s.client.Context(), md.Copy()))
	defer cancel()
	etcd, err := p.etcd.NewStream(ctx, bothWaysDesc, s.method)
	if err != nil {
		s.etcdErr, s.endedAt = err, time.Now()
		return err
	}
	s.etcd, s.ctx = etcd, ctx
	s.askFlag()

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
	if err == nil {
		err = s.waitToEnd()
	}
	if err != nil {
		return err
	}
	if s.endDid != record.DidAnswered { // the trailer belongs to the refusal that was answered
		s.client.SetTrailer(etcd.Trailer())
	}
	if errors.Is(s.ended, io.EOF) {
		return nil
	}
	return s.ended // the status etcd sent, passed on as it is
}

// askFlag asks the flag, if there is one, what it decides about this stream.
func (s *stream) askFlag() {
	b := s.breaker
	switch {
	case b == nil:
	case s.method == watchMethod && b.Watch != nil:
		s.watch = b.Watch()
	case isCall(s.method) && b.Call != nil:
		s.call = b.Call(s.method)
	}
}

// waitToEnd is for a refusal the flag holds back.
func (s *stream) waitToEnd() error {
	if wait := time.Until(s.endAt); wait > 0 {
		select {
		case <-time.After(wait):
		case <-s.client.Context().Done():
			return status.FromContextError(s.client.Context().Err()).Err()
		}
	}
	return nil
}

// ending is what the close line says about how etcd ended the stream.
func (s *stream) ending() *record.Ending {
	return &record.Ending{TIn: s.messages.clock.At(s.endedAt), StatusIn: code(s.etcdErr),
		Did: s.endDid, Compacted: breaks.Compacted(s.etcdErr)}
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
		m.method = s.method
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
	m, err := s.judgeRequest(m)
	if err == nil {
		err = s.etcd.SendMsg(&m.out)
	}
	s.messages.write(m, err == nil) // after SendMsg: nothing is logged as sent before gRPC has it
	return err == nil
}
