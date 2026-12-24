package minus

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// judgeRequest applies the flag's verdict to a request before it goes to etcd. It returns an error
// only when the stream was over while the request was held: then it must not be sent.
func (s *stream) judgeRequest(m message) (message, error) {
	if s.call.Request == nil {
		return m, nil
	}
	v, err := s.call.Request(m.arrived, m.in)
	if err != nil {
		log.Fatalf("deciding about request %d of stream %d: %v", m.line.Pos, s.id, err)
	}
	if v.Instead != nil {
		log.Fatalf("stream %d: the flag may ask instead only for a refusal", s.id)
	}
	s.mustBeShort(m.arrived, v.Until)
	s.askFirst(v.First, m.arrived)
	if v.Bytes != nil && !bytes.Equal(v.Bytes, m.in) {
		m.out, m.did = v.Bytes, record.DidAltered
	}
	if !v.Until.After(m.arrived) {
		return m, nil
	}
	// The log follows the verdict, also when the wait is over by the time minus gets to it.
	if m.did == record.DidNothing {
		m.did = record.DidHeld
	}
	wait := time.Until(v.Until)
	if wait <= 0 {
		return m, nil
	}
	select {
	case <-time.After(wait):
		return m, nil
	case <-s.ctx.Done():
		m.did = record.DidHeld // it never left, and the flag was still holding it
		return m, s.ctx.Err()
	}
}

// mustBeShort stops a hold that is too long, counted from when the message arrived.
func (s *stream) mustBeShort(arrived, until time.Time) {
	if wait := until.Sub(arrived); wait > s.limit {
		log.Fatalf("stream %d: the flag would hold a message for %v, more than %v", s.id, wait, s.limit)
	}
}

// askFirst asks etcd what the flag wants asked before a message is passed on.
func (s *stream) askFirst(asks []breaks.Ask, arrived time.Time) {
	for _, a := range asks {
		if _, refused := s.ask(a, arrived); refused != nil && a.Check == nil {
			log.Fatalf("stream %d: asking %s of etcd first: %v", s.id, a.Method, refused)
		}
	}
}

// ask makes a call of minus's own. It is logged as a stream of its own that says which stream of
// the client it was made for, and never in the request log, which lists what the client asked.
// The client's message waits for it, so it must be over within the limit from that one's arrival.
func (s *stream) ask(a breaks.Ask, arrived time.Time) (answers [][]byte, refused error) {
	id := s.messages.open(a.Method, s.id)
	// A client that leaves now must not leave etcd with half of what the flag does.
	ctx, cancel := context.WithDeadline(context.WithoutCancel(s.ctx), arrived.Add(s.limit))
	defer cancel()
	refused = s.exchange(ctx, id, a, &answers)
	// etcd knows the deadline too, and its word that it is over may be here before ctx says so.
	if ctx.Err() != nil || status.Code(refused) == codes.DeadlineExceeded {
		log.Fatalf("stream %d: asking %s of etcd took more than %v from the arrival of the client's message: %v",
			s.id, a.Method, s.limit, refused)
	}
	s.messages.close(id, refused, &record.Ending{TIn: s.messages.clock.Now(), StatusIn: code(refused),
		Compacted: breaks.Compacted(refused)})
	if a.Check != nil {
		if err := a.Check(answers, refused); err != nil {
			log.Fatalf("stream %d: %v", s.id, fmt.Errorf("asking %s of etcd: %w", a.Method, err))
		}
	}
	return answers, refused
}

// exchange sends the request of an own call and reads and logs what etcd says.
func (s *stream) exchange(ctx context.Context, id int, a breaks.Ask, answers *[][]byte) error {
	request := s.messages.received(id, requestSide, 1, time.Now(), a.Request)
	request.method = a.Method
	etcd, err := s.proxy.etcd.NewStream(ctx, bothWaysDesc, a.Method)
	if err == nil {
		// A request that etcd does not take any more ends in the error of the first answer.
		err = etcd.SendMsg(&request.out)
	}
	s.messages.write(request, err == nil)
	if etcd == nil {
		return err
	}
	if err := etcd.CloseSend(); err != nil {
		return err
	}
	for pos := 1; ; pos++ {
		var data []byte
		if err := etcd.RecvMsg(&data); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		m := s.messages.received(id, responseSide, pos, time.Now(), data)
		m.method = a.Method
		s.messages.write(m, true) // minus has taken it: what it does with it is on the client's stream
		*answers = append(*answers, data)
	}
}
