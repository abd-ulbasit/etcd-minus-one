package minus

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/protobuf/proto"
)

// many is enough messages that they pile up in the proxy, which is when it could mix them up.
const many = 500

func TestPassesManyAnswersOnInOrderAndOnce(t *testing.T) {
	store := standIn(func(_ any, s grpc.ServerStream) error {
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			return err
		}
		for i := range many {
			answer := fmt.Appendf(nil, "%d", i)
			if err := s.SendMsg(&answer); err != nil {
				return err
			}
		}
		return nil
	})
	stream, _ := open(context.Background(), t, serve(t, store), io.Discard)
	s := stream()
	request := rangeRequest(t)
	if err := s.SendMsg(&request); err != nil {
		t.Fatal(err)
	}
	for i := range many {
		var got []byte
		if err := s.RecvMsg(&got); err != nil {
			t.Fatalf("answer %d: %v", i, err)
		}
		if string(got) != fmt.Sprint(i) {
			t.Fatalf("answer %d is %q", i, got)
		}
	}
	if err := finish(t, s); err != io.EOF {
		t.Errorf("want no more answers and a clean end, got %v", err)
	}
}

// Every stream is busy at the same moment here. A proxy that mixed them up could give one watch the
// change that was hidden from another.
func TestKeepsBusyStreamsApart(t *testing.T) {
	const streams = 16
	store := standIn(func(_ any, s grpc.ServerStream) error {
		var name []byte
		if err := s.RecvMsg(&name); err != nil {
			return err
		}
		for i := range many {
			answer := fmt.Appendf(nil, "%s-%d", name, i)
			if err := s.SendMsg(&answer); err != nil {
				return err
			}
		}
		return nil
	})
	stream, _ := open(context.Background(), t, serve(t, store), io.Discard)
	results := make(chan error, streams)
	for n := range streams {
		s := stream()
		go func() { results <- readsOnlyItsOwn(s, fmt.Sprintf("stream%d", n)) }()
	}
	for range streams {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

func readsOnlyItsOwn(s grpc.ClientStream, name string) error {
	request := []byte(name)
	if err := s.SendMsg(&request); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for i := range many {
		var got []byte
		if err := s.RecvMsg(&got); err != nil {
			return fmt.Errorf("%s, answer %d: %w", name, i, err)
		}
		if want := fmt.Sprintf("%s-%d", name, i); string(got) != want {
			return fmt.Errorf("%s got %q, want %q", name, got, want)
		}
	}
	return nil
}

// numbered makes many requests that carry their place as the revision. Which of them have a limit,
// and so another line in the log, is random, to show the order of the lines.
func numbered(t *testing.T, seed uint64) (requests [][]byte, log string) {
	t.Helper()
	random := rand.New(rand.NewPCG(seed, 0))
	for i := range many {
		r := &pb.RangeRequest{Key: []byte("k"), Revision: int64(i + 1)}
		line := "KV/Range one-key revision\n"
		if random.IntN(2) == 0 {
			r.Limit, line = 1, "KV/Range one-key limit revision\n"
		}
		b, err := proto.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		requests, log = append(requests, b), log+line
	}
	return requests, log
}

func TestPassesManyRequestsOnInOrderAndOnce(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	requests, wantLog := numbered(t, seed)
	seen := make(chan []int64, 1)
	store := standIn(func(_ any, s grpc.ServerStream) error {
		var revisions []int64
		for {
			var m []byte
			var r pb.RangeRequest
			if err := s.RecvMsg(&m); err != nil {
				seen <- revisions
				return nil
			}
			if err := proto.Unmarshal(m, &r); err != nil {
				return err
			}
			revisions = append(revisions, r.Revision)
		}
	})
	var log syncBuffer
	stream, _ := open(context.Background(), t, serve(t, store), &log)
	s := stream()
	for _, r := range requests {
		if err := s.SendMsg(&r); err != nil {
			t.Fatal(err)
		}
	}
	if err := finish(t, s); err != io.EOF {
		t.Fatalf("want a clean end, got %v", err)
	}
	revisions := <-seen
	if len(revisions) != many {
		t.Fatalf("etcd saw %d requests, want %d", len(revisions), many)
	}
	for i, revision := range revisions {
		if revision != int64(i+1) {
			t.Fatalf("request %d that etcd saw is number %d", i+1, revision)
		}
	}
	if log.String() != wantLog {
		t.Errorf("the log does not list the requests in the order they were sent")
	}
}

// slowLog takes its time over a line, and notes whether the request reached etcd in the meantime.
type slowLog struct {
	arrived chan struct{}
	early   chan bool
}

func (l slowLog) Write(p []byte) (int, error) {
	select {
	case <-l.arrived:
		l.early <- true
	case <-time.After(200 * time.Millisecond):
		l.early <- false
	}
	return len(p), nil
}

func TestLogsARequestThenSendsItToTheSameMethodWithTheDeadline(t *testing.T) {
	log := slowLog{arrived: make(chan struct{}), early: make(chan bool, 1)}
	type call struct {
		method   string
		deadline time.Time
	}
	calls := make(chan call, 1)
	store := standIn(func(_ any, s grpc.ServerStream) error {
		method, _ := grpc.MethodFromServerStream(s)
		deadline, _ := s.Context().Deadline()
		calls <- call{method, deadline}
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			return err
		}
		close(log.arrived)
		return s.SendMsg(&m)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	const watch = "/etcdserverpb.Watch/Watch"
	s, err := dial(t, serve(t, store), log).NewStream(ctx, bothWays, watch)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, s, []byte{})
	got := <-calls
	if got.method != watch {
		t.Errorf("etcd was asked for %s, want %s", got.method, watch)
	}
	// gRPC sends the time that is left, so the two ends differ by the time on the way.
	want, _ := ctx.Deadline()
	if got.deadline.IsZero() || got.deadline.Sub(want).Abs() > time.Second {
		t.Errorf("etcd got the deadline %v, the client set %v", got.deadline, want)
	}
	if <-log.early {
		t.Error("the request reached etcd before it was in the log")
	}
}

// etcd lets a client ping every 5 seconds, and the API server pings every 30. A proxy that allows
// less cuts off a quiet watch, and the reconnect could hide or heal a break. The gRPC client pings at
// most every 10 seconds; with the gRPC server's own limit the third or fourth ping ends the stream.
func TestKeepsAQuietClientThatPings(t *testing.T) {
	t.Parallel()
	conn := dial(t, serve(t, standIn(echo)), io.Discard,
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 10 * time.Second}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := conn.NewStream(ctx, bothWays, method)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, s, rangeRequest(t))
	ended := make(chan error, 1)
	again := rangeRequest(t)
	go func() {
		var got []byte
		ended <- s.RecvMsg(&got)
	}()
	select {
	case err := <-ended:
		t.Fatalf("the quiet stream ended: %v", err)
	case <-time.After(45 * time.Second):
	}
	// The stream still carries a message.
	if err := s.SendMsg(&again); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
}
