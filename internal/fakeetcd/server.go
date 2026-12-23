// Package fakeetcd is a small gRPC server that speaks the part of etcd's API a watch needs, and
// sends each watch message only when a test says so.
//
// It exists because real etcd cannot be told in which order to send. Tests use it to play one exact
// order of events through minus and etcd's own client. Only tests import it.
//
// If it were wrong, a test would pass or fail on messages that real etcd would never send, or that
// the test did not ask for, and every verdict built on that test would be worth nothing.
package fakeetcd

import (
	"errors"
	"net"
	"sync"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
)

// Server is one scripted etcd. Its methods may be called from any goroutine. A call that makes no
// sense fails the test with Errorf and changes nothing.
type Server struct {
	pb.UnimplementedKVServer
	pb.UnimplementedWatchServer

	t    testing.TB
	addr string

	// mu covers everything below, and every send on a watch stream: gRPC does not allow two sends
	// at once, and holding it keeps messages in the order of the calls.
	mu      sync.Mutex
	log     []change
	streams map[*stream]bool
}

// Start listens on a free port of 127.0.0.1 and stops with the test.
func Start(t testing.TB) *Server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("fakeetcd: listening on 127.0.0.1: %v", err)
	}
	s := &Server{t: t, addr: l.Addr().String(), streams: map[*stream]bool{}}
	// Stop must wait for the handlers: one that calls Errorf after the test has ended panics.
	g := grpc.NewServer(grpc.WaitForHandlers(true))
	pb.RegisterKVServer(g, s)
	pb.RegisterWatchServer(g, s)
	done := make(chan error, 1)
	go func() { done <- g.Serve(l) }()
	t.Cleanup(func() {
		g.Stop()
		// A short test can end before Serve has begun. Then Serve closes the listener and says this.
		if err := <-done; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("fakeetcd: serving on %s: %v", s.addr, err)
		}
	})
	return s
}

// Addr is where a client connects, without TLS.
func (s *Server) Addr() string { return s.addr }
