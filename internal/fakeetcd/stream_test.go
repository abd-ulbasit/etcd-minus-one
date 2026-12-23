package fakeetcd

import (
	"context"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// These tests speak gRPC without etcd's client, which hides status codes, shares streams between
// watches and reconnects by itself.

// open starts a watch stream of its own with one watch of key on it.
func open(t *testing.T, s *Server, key string) pb.Watch_WatchClient {
	t.Helper()
	conn, err := grpc.NewClient(s.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	t.Cleanup(func() {
		cancel()
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	w, err := pb.NewWatchClient(conn).Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	create(t, w, key)
	return w
}

func create(t *testing.T, w pb.Watch_WatchClient, key string) {
	t.Helper()
	r := &pb.WatchCreateRequest{Key: []byte(key)}
	if err := w.Send(&pb.WatchRequest{RequestUnion: &pb.WatchRequest_CreateRequest{CreateRequest: r}}); err != nil {
		t.Fatal(err)
	}
	if m := recv(t, w); !m.Created {
		t.Fatalf("got %v, want the answer to the create", m)
	}
}

func recv(t *testing.T, w pb.Watch_WatchClient) *pb.WatchResponse {
	t.Helper()
	m, err := w.Recv()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func wait(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(patience):
		t.Fatalf("waited %v for %s", patience, what)
	}
}

func TestProgressAndDisconnectReachEveryStream(t *testing.T) {
	s := Start(t)
	streams := []pb.Watch_WatchClient{open(t, s, "a"), open(t, s, "b"), open(t, s, "c")}
	rev := s.Write("PUT", "a")
	s.Progress()
	for i, w := range streams {
		if m := recv(t, w); m.WatchId != -1 || m.Header.Revision != rev {
			t.Errorf("stream %d: got %v, want progress at %d", i, m, rev)
		}
	}
	s.Disconnect()
	// Nothing here reconnects, so the count cannot rise again.
	if n := s.Watches(); n != 0 {
		t.Errorf("Watches() = %d right after Disconnect, want 0", n)
	}
	// etcd's client also resumes after other codes, so only this can tell them apart.
	for i, w := range streams {
		if m, err := w.Recv(); status.Code(err) != codes.Unavailable {
			t.Errorf("stream %d: got %v, %v, want Unavailable", i, m, err)
		}
	}
}

func TestProgressSkipsAStreamWithoutAWatch(t *testing.T) {
	s := Start(t)
	empty := open(t, s, "a")
	cancel := &pb.WatchCancelRequest{WatchId: 0}
	if err := empty.Send(&pb.WatchRequest{RequestUnion: &pb.WatchRequest_CancelRequest{CancelRequest: cancel}}); err != nil {
		t.Fatal(err)
	}
	if m := recv(t, empty); !m.Canceled {
		t.Fatalf("got %v, want the answer to the cancel", m)
	}
	open(t, s, "b") // so that Progress has a watch to speak to
	s.Progress()
	// A progress message on the empty stream would be ahead of this answer.
	create(t, empty, "a")
}

// held stands in for a test that is slow to take a failure, and keeps what the server wants run
// when the test ends.
type held struct {
	testing.TB
	entered, release chan struct{}
	cleanup          func()
}

func (h *held) Cleanup(f func()) { h.cleanup = f }

func (h *held) Errorf(string, ...any) {
	close(h.entered)
	<-h.release
}

// An Errorf that arrives after its test has ended panics, so stopping must wait for the handlers.
func TestStoppingWaitsForAHandlerThatIsFailingTheTest(t *testing.T) {
	h := &held{TB: t, entered: make(chan struct{}), release: make(chan struct{})}
	w := open(t, Start(h), "a")
	r := &pb.WatchCreateRequest{Key: []byte("a"), PrevKv: true}
	if err := w.Send(&pb.WatchRequest{RequestUnion: &pb.WatchRequest_CreateRequest{CreateRequest: r}}); err != nil {
		t.Fatal(err)
	}
	wait(t, h.entered, "the server to fail the test")
	stopped := make(chan struct{})
	go func() {
		h.cleanup()
		close(stopped)
	}()
	if m, err := w.Recv(); err == nil { // the connection is closed: stopping is under way
		t.Fatalf("got %v, want the stream to end", m)
	}
	// Only time can show that something does not happen. A slow machine can only hide the mistake
	// this looks for, never fail a right server.
	select {
	case <-stopped:
		t.Error("stopped while a handler was still failing the test")
	case <-time.After(200 * time.Millisecond):
	}
	close(h.release)
	wait(t, stopped, "the server to stop")
}
