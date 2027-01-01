package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"

	"github.com/abd-ulbasit/etcd-minus-one/internal/runshape"
)

// parts are what each row does in the middle of the frame. Rows 3 and 4 differ only in the flag
// of minus, and so do not differ here.
var parts = map[int]func(*story){
	1: func(s *story) { s.remove(ghost) },
	// The delete follows at once: a swap that gets no next change within 3 s ends minus.
	2: func(s *story) { s.put(ghost, "v2"); s.remove(ghost) },
	3: func(s *story) { s.put(ghost, "v1") },
	4: func(s *story) { s.put(ghost, "v1") },
	5: func(s *story) { s.race(ghost) },
	6: func(s *story) { s.put(ghost, "v1"); s.get(ghost) },
	7: func(s *story) { s.restore(ghost) },
	8: (*story).compacted,
	// The read that minus answers from the past is the first get after the update.
	9: func(s *story) { s.put(ghost, "v2"); s.get(ghost); s.get(ghost) },
}

// race is row 5: two clients update the key from the same revision. Where minus holds the first
// one, the second is sent and answered while it waits.
func (s *story) race(key string) {
	if s.err != nil {
		return
	}
	from := s.mod[key]
	type outcome struct {
		revision int64
		err      error
	}
	sending, first := make(chan struct{}), make(chan outcome, 1)
	go func() {
		close(sending)
		revision, err := update(s.ctx, s.writer, key, from, "first")
		first <- outcome{revision, err}
	}()
	<-sending
	// Twice what the rule wants: the first client's call may start some time after "sending". In the
	// break and the twin it is held for 2 s, so there is room on both sides.
	time.Sleep(2 * runshape.Apart)
	revision, err := update(s.ctx, s.second, key, from, "second")
	earlier := <-first
	s.err = errors.Join(earlier.err, err)
	s.mod[key] = max(revision, earlier.revision)
	s.last = s.mod[key]
}

// update puts value if the key is still at revision mod. If it is not, it tries once more from the
// revision it is told, as a client of Kubernetes would.
func update(ctx context.Context, c *client.RecordingClient, key string, mod int64, value string) (int64, error) {
	for range 2 {
		response, err := commit(ctx, c, key, mod, clientv3.OpPut(key, value))
		if err != nil {
			return 0, err
		}
		if response.Succeeded {
			return response.Header.Revision, nil
		}
		found := response.Responses[0].GetResponseRange().GetKvs()
		if len(found) != 1 {
			return 0, fmt.Errorf("updating %s from revision %d: refused, and the key is not there", key, mod)
		}
		mod = found[0].ModRevision
	}
	return 0, fmt.Errorf("updating %s to %q: refused twice, last at revision %d", key, value, mod)
}

// restore is row 7. etcd's folder is copied, more is written, and a copy is put back. made is the
// key that is created between the two stops. The watch must have each change before etcd is stopped:
// after the copy that shows it was open again.
func (s *story) restore(made string) {
	s.seen()
	s.outage()
	for i := range 5 {
		s.put(keep, fmt.Sprintf("before-%d", i))
	}
	s.put(made, "v1")
	s.seen()
	s.outage()
	s.get(made)
	// Where the old copy was put back, keep is no longer where we left it, so these may try twice.
	for i := range 20 {
		if s.err != nil {
			return
		}
		s.mod[keep], s.err = update(s.ctx, s.writer, keep, s.mod[keep], fmt.Sprintf("after-%d", i))
		s.last = s.mod[keep]
	}
}

// compacted is row 8: a list, writes of keys that it asked for, a clean-up of history, and the same
// list at the old revision, which is how page two of a list is asked.
func (s *story) compacted() {
	prefix := s.row.Target
	end := clientv3.GetPrefixRangeEnd(prefix)
	old := s.list(prefix, end, 0)
	s.put(ghost, "v2")
	s.put(keep, "page two")
	if s.err != nil {
		return
	}
	if _, err := s.writer.Compact(s.ctx, s.last); err != nil {
		s.err = fmt.Errorf("compacting at revision %d: %w", s.last, err)
	}
	s.list(prefix, end, old)
}
