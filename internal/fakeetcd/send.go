package fakeetcd

import (
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// Send gives the watch that covers key the oldest change of that key it has not been sent yet, in a
// message of its own. Exactly one open watch must cover the key.
func (s *Server) Send(key string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var (
		to    *stream
		id    int64
		found int
	)
	for st := range s.streams {
		for watchID, w := range st.watches {
			if covers(w.key, w.end, key) {
				to, id, found = st, watchID, found+1
			}
		}
	}
	if found != 1 {
		s.t.Errorf("fakeetcd: Send(%q): %d watches cover the key, want 1", key, found)
		return
	}
	w := to.watches[id]
	for _, c := range s.log {
		rev := c.kv.ModRevision
		if string(c.kv.Key) != key || rev < w.from || rev <= w.sent[key] {
			continue
		}
		w.sent[key] = rev
		// The header carries the revision of the change, as for an etcd watch that is up to date.
		s.send(to, &pb.WatchResponse{Header: s.header(rev), WatchId: id, Events: []*mvccpb.Event{{Type: c.typ, Kv: c.kv}}})
		return
	}
	s.t.Errorf("fakeetcd: Send(%q): nothing owed to the watch", key)
}

// Progress says, once on each stream that has a watch, that everything up to the current revision
// has been seen. It does not check that this is true: a test may need to lie. The client gives the
// message to every watch on the stream, whether or not the watch asked for progress.
func (s *Server) Progress() {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	sent := false
	for st := range s.streams {
		if len(st.watches) > 0 {
			s.send(st, &pb.WatchResponse{Header: s.header(s.revision()), WatchId: clientv3.InvalidWatchID})
			sent = true
		}
	}
	if !sent {
		s.t.Errorf("fakeetcd: Progress: no watch is open")
	}
}

// send puts one message on a stream. s.mu is held.
func (s *Server) send(st *stream, m *pb.WatchResponse) {
	s.t.Helper()
	if err := st.grpc.Send(m); err != nil {
		s.t.Errorf("fakeetcd: sending %v: %v", m, err)
	}
}

// Disconnect ends every open watch stream with Unavailable. What was sent before still arrives.
func (s *Server) Disconnect() {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.streams) == 0 {
		s.t.Errorf("fakeetcd: Disconnect: no watch stream is open")
	}
	// Forgetting the streams now, not when their handlers return, means Watches() cannot still
	// count a watch that is already cut.
	for st := range s.streams {
		close(st.drop)
		delete(s.streams, st)
	}
}
