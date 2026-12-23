package fakeetcd

import (
	"context"
	"slices"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// change is one write. kv is the key as the write left it: after a delete it holds only the key and
// the revision, which is what etcd sends for one.
type change struct {
	typ mvccpb.Event_EventType
	kv  *mvccpb.KeyValue
}

// revision is the store's revision now. As in etcd, an empty store is at revision 1 and the first
// write gets 2. So no real revision is ever 0, which clients read as "now". s.mu is held.
func (s *Server) revision() int64 { return int64(len(s.log)) + 1 }

// state is every key that exists after the write with this revision. s.mu is held.
func (s *Server) state(revision int64) map[string]*mvccpb.KeyValue {
	keys := map[string]*mvccpb.KeyValue{}
	for _, c := range s.log[:revision-1] {
		if c.typ == mvccpb.Event_DELETE {
			delete(keys, string(c.kv.Key))
		} else {
			keys[string(c.kv.Key)] = c.kv
		}
	}
	return keys
}

// Write puts or deletes a key and returns the revision of that write. It sends nothing.
func (s *Server) Write(typ, key string) int64 {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	rev := s.revision() + 1
	old := s.state(s.revision())[key]
	c := change{kv: &mvccpb.KeyValue{Key: []byte(key), ModRevision: rev}}
	switch {
	case typ == "PUT":
		c.typ, c.kv.CreateRevision, c.kv.Version = mvccpb.Event_PUT, rev, 1
		if old != nil {
			c.kv.CreateRevision, c.kv.Version = old.CreateRevision, old.Version+1
		}
	case typ == "DELETE" && old != nil:
		c.typ = mvccpb.Event_DELETE
	case typ == "DELETE":
		s.t.Errorf("fakeetcd: Write(DELETE, %q): the key does not exist", key)
		return 0
	default:
		s.t.Errorf("fakeetcd: Write(%q, %q): the type must be PUT or DELETE", typ, key)
		return 0
	}
	s.log = append(s.log, c)
	return rev
}

// At is what the key was after the write with this revision.
func (s *Server) At(key string, revision int64) (modRevision int64, exists bool) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision < 1 || revision > s.revision() {
		s.t.Errorf("fakeetcd: At(%q, revision %d): the store has revisions 1 to %d", key, revision, s.revision())
		return 0, false
	}
	kv, ok := s.state(revision)[key]
	return kv.GetModRevision(), ok
}

// covers says whether a request for key and end asks about name, by etcd's rules: no end means one
// key, an end of one zero byte means every key from key on.
func covers(key, end []byte, name string) bool {
	switch {
	case len(end) == 0:
		return name == string(key)
	case string(end) == "\x00":
		return name >= string(key)
	default:
		return name >= string(key) && name < string(end)
	}
}

// Range answers a read of one key or a range, now or at an old revision.
func (s *Server) Range(_ context.Context, req *pb.RangeRequest) (*pb.RangeResponse, error) {
	// Only these three fields are served. Any other would change the answer, so it must not be
	// dropped in silence.
	served := &pb.RangeRequest{Key: req.Key, RangeEnd: req.RangeEnd, Revision: req.Revision}
	if !proto.Equal(req, served) {
		return nil, status.Errorf(codes.Unimplemented, "fakeetcd: range option not served: %v", req)
	}
	if len(req.Key) == 0 {
		return nil, rpctypes.ErrGRPCEmptyKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Revision > s.revision() {
		return nil, rpctypes.ErrGRPCFutureRev
	}
	at := req.Revision
	if at <= 0 {
		at = s.revision()
	}
	state := s.state(at)
	var names []string
	for name := range state {
		if covers(req.Key, req.RangeEnd, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	resp := &pb.RangeResponse{Header: s.header(s.revision()), Count: int64(len(names))}
	for _, name := range names {
		resp.Kvs = append(resp.Kvs, state[name])
	}
	return resp, nil
}

func (s *Server) header(revision int64) *pb.ResponseHeader {
	return &pb.ResponseHeader{Revision: revision}
}
