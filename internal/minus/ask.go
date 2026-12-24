package minus

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"time"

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
	s.askFirst(v.First)
	s.mustBeShort(v.Until)
	if v.Bytes != nil && !bytes.Equal(v.Bytes, m.in) {
		m.out, m.did = v.Bytes, record.DidAltered
	}
	wait := time.Until(v.Until)
	if !v.Until.After(m.arrived) || wait <= 0 {
		return m, nil
	}
	if m.did == record.DidNothing {
		m.did = record.DidHeld
	}
	select {
	case <-time.After(wait):
		return m, nil
	case <-s.ctx.Done():
		m.did = record.DidHeld // it never left, and the flag was still holding it
		return m, s.ctx.Err()
	}
}

func (s *stream) mustBeShort(until time.Time) {
	if wait := time.Until(until); wait > HoldLimit {
		log.Fatalf("stream %d: the flag would hold a message for %v, more than %v", s.id, wait, HoldLimit)
	}
}

// askFirst asks etcd what the flag wants asked before a message is passed on.
func (s *stream) askFirst(asks []breaks.Ask) {
	for _, a := range asks {
		if _, refused := s.ask(a); refused != nil && a.Check == nil {
			log.Fatalf("stream %d: asking %s of etcd first: %v", s.id, a.Method, refused)
		}
	}
}

// ask makes a call of minus's own. It is logged as a stream of its own that says which stream of
// the client it was made for, and never in the request log, which lists what the client asked.
func (s *stream) ask(a breaks.Ask) (answers [][]byte, refused error) {
	id := s.messages.open(a.Method, s.id)
	// A client that leaves now must not leave etcd with half of what the flag does.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), HoldLimit)
	defer cancel()
	refused = s.exchange(ctx, id, a, &answers)
	if ctx.Err() != nil {
		log.Fatalf("stream %d: asking %s of etcd took more than %v: %v", s.id, a.Method, HoldLimit, refused)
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
