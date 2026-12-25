package minus

import (
	"slices"
	"time"

	"google.golang.org/grpc/status"
)

// outbox is what one stream has taken from its queue and not yet sent.
type outbox struct {
	queue   <-chan message // nil once it is closed and empty
	room    int            // how many may wait behind one that is not due
	waiting []message      // in the order they are to leave
}

// answersToClient passes the answers on, each not before its time. The one due first leaves first,
// and those due at the same time leave in the order they were queued. So an answer overtakes a held
// one only if the flag gave it an earlier time.
func (s *stream) answersToClient(queue <-chan message) error {
	out := &outbox{queue: queue, room: cap(queue)}
	for {
		if len(out.waiting) == 0 {
			if out.queue == nil {
				return nil
			}
			m, open := <-out.queue
			s.take(out, m, open)
			continue
		}
		next := out.waiting[0]
		if wait := time.Until(next.at); wait > 0 {
			if err := s.waitFor(out, wait); err != nil {
				s.neverSent(out)
				return err
			}
			continue
		}
		// What arrived while this one was held may be due before it.
		if next.at.After(next.arrived) && s.takeArrived(out) {
			continue
		}
		err := s.client.SendMsg(&next.out)
		s.messages.write(next, err == nil)
		out.waiting = out.waiting[1:]
		if err != nil {
			s.neverSent(out)
			return err
		}
	}
}

// take puts an answer from the queue in its place. One of which nothing leaves is logged at once.
func (s *stream) take(out *outbox, m message, open bool) {
	if !open {
		out.queue = nil
		return
	}
	if m.hidden || m.lost {
		s.messages.write(m, false)
		return
	}
	i := slices.IndexFunc(out.waiting, func(w message) bool { return w.at.After(m.at) })
	if i < 0 {
		i = len(out.waiting)
	}
	out.waiting = slices.Insert(out.waiting, i, m)
}

// waitFor waits for the time of the next answer, or for another one.
func (s *stream) waitFor(out *outbox, wait time.Duration) error {
	select {
	case m, open := <-out.queue:
		s.take(out, m, open)
		if len(out.waiting) > out.room+1 {
			noRoom(s.id, out.room)
		}
	case <-time.After(wait):
	case <-s.client.Context().Done():
		return status.FromContextError(s.client.Context().Err()).Err()
	}
	return nil
}

// takeArrived takes what is in the queue now, and says whether there was anything.
func (s *stream) takeArrived(out *outbox) bool {
	arrived := len(out.queue)
	for range arrived {
		m, open := <-out.queue
		s.take(out, m, open)
	}
	return arrived > 0
}

// neverSent logs what was waiting when the stream was over. The rest of the queue is relay's.
func (s *stream) neverSent(out *outbox) {
	for _, m := range out.waiting {
		s.messages.write(m, false)
	}
}
