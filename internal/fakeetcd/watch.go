package fakeetcd

import (
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type watchStream = grpc.BidiStreamingServer[pb.WatchRequest, pb.WatchResponse]

// stream is one gRPC watch stream. A client puts several watches on it.
type stream struct {
	grpc    watchStream
	drop    chan struct{} // closed by Disconnect
	nextID  int64         // etcd counts watch IDs from 0 on each stream
	watches map[int64]*watch
}

type watch struct {
	key, end []byte
	from     int64            // the first revision this watch asked for
	sent     map[string]int64 // per key, the revision of the last change sent
}

// Watch serves one stream until the client leaves or Disconnect cuts it.
func (s *Server) Watch(g watchStream) error {
	st := &stream{grpc: g, drop: make(chan struct{}), watches: map[int64]*watch{}}
	s.mu.Lock()
	s.streams[st] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.streams, st)
		s.mu.Unlock()
	}()

	// Recv blocks, so it gets its own goroutine. It ends when this handler returns.
	failed := make(chan error, 1)
	go func() { failed <- s.receive(st) }()
	select {
	case <-st.drop:
		return status.Error(codes.Unavailable, "fakeetcd: disconnected by the test")
	case err := <-failed:
		return err
	}
}

func (s *Server) receive(st *stream) error {
	for {
		req, err := st.grpc.Recv()
		if err != nil {
			return err
		}
		if err := s.handle(st, req); err != nil {
			return err
		}
	}
}

// handle answers one request. A progress request is accepted and ignored: only Progress sends.
func (s *Server) handle(st *stream, req *pb.WatchRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.streams[st] { // cut while the request was on its way
		return nil
	}
	switch r := req.RequestUnion.(type) {
	case *pb.WatchRequest_CreateRequest:
		return s.create(st, r.CreateRequest)
	case *pb.WatchRequest_CancelRequest:
		id := r.CancelRequest.WatchId
		if st.watches[id] == nil {
			return nil // etcd says nothing about a watch it does not have
		}
		delete(st.watches, id)
		return st.grpc.Send(&pb.WatchResponse{Header: s.header(s.revision()), WatchId: id, Canceled: true})
	}
	return nil
}

// create registers a watch and confirms it. The client sends one create at a time and takes the next
// "created" answer to be for it. It reads watch ID -1 there as a refusal, so IDs start at 0.
func (s *Server) create(st *stream, c *pb.WatchCreateRequest) error {
	if why := refusal(c); why != "" {
		s.t.Errorf("fakeetcd: watch of %q: %s", c.Key, why)
		return status.Error(codes.InvalidArgument, "fakeetcd: "+why)
	}
	w := &watch{key: c.Key, end: c.RangeEnd, from: c.StartRevision, sent: map[string]int64{}}
	if w.from == 0 {
		w.from = s.revision() + 1
	}
	id := st.nextID
	st.nextID++
	st.watches[id] = w
	// The client resumes a watch that started at 0 from this header revision until it has seen
	// more, so it can be sent the write at that revision again, as with etcd.
	return st.grpc.Send(&pb.WatchResponse{Header: s.header(s.revision()), WatchId: id, Created: true})
}

// refusal says why a create is not served, or "" if it is. etcd refuses the last two as well.
// Accepting them would answer a test that computed a wrong start or end with plausible messages.
func refusal(c *pb.WatchCreateRequest) string {
	switch {
	case c.PrevKv || len(c.Filters) > 0 || c.WatchId != 0:
		return "previous values, filters and chosen IDs are not served"
	case c.StartRevision < 0:
		return "negative start revision"
	case len(c.RangeEnd) > 0 && string(c.RangeEnd) != "\x00" && string(c.RangeEnd) <= string(c.Key):
		return "the range covers no key"
	}
	return ""
}

// Watches is the number of open watches. After Disconnect it is 0 until a client creates them again.
func (s *Server) Watches() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for st := range s.streams {
		n += len(st.watches)
	}
	return n
}
