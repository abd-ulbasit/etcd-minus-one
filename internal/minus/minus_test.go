package minus

import (
	"bytes"
	"context"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const method = "/etcdserverpb.KV/Range"

// syncBuffer lets a test read the request log while the proxy may still be writing it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func serve(t *testing.T, s *grpc.Server) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	t.Cleanup(s.Stop)
	return l.Addr().String()
}

// standIn is a server in the place of etcd that handles every call with handle.
func standIn(handle grpc.StreamHandler) *grpc.Server {
	return grpc.NewServer(grpc.ForceServerCodec(rawCodec{}), grpc.UnknownServiceHandler(handle),
		grpc.MaxRecvMsgSize(math.MaxInt32))
}

// echo answers each message with the same bytes.
func echo(_ any, s grpc.ServerStream) error {
	for {
		var m []byte
		if err := s.RecvMsg(&m); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if err := s.SendMsg(&m); err != nil {
			return err
		}
	}
}

// dial builds the proxy in front of the etcd at target and returns a client connected to it.
func dial(t *testing.T, target string, log io.Writer, options ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	proxy, err := New(Options{Etcd: target, Requests: log})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient(serve(t, proxy), append(options, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{}), grpc.MaxCallRecvMsgSize(math.MaxInt32)))...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

var bothWays = &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}

// open builds the proxy in front of the etcd at target. It returns a function that starts a new stream
// through it each time it is called, and one that makes the client leave.
// The timeout turns a message that never arrives into a failure.
func open(ctx context.Context, t *testing.T, target string, log io.Writer) (func() grpc.ClientStream, context.CancelFunc) {
	t.Helper()
	conn := dial(t, target, log)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	t.Cleanup(cancel)
	return func() grpc.ClientStream {
		s, err := conn.NewStream(ctx, bothWays, method)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}, cancel
}

// roundTrip sends one message and fails unless the same bytes come back.
func roundTrip(t *testing.T, s grpc.ClientStream, sent []byte) {
	t.Helper()
	if err := s.SendMsg(&sent); err != nil {
		t.Fatal(err)
	}
	var got []byte
	if err := s.RecvMsg(&got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, sent) {
		t.Fatalf("bytes changed on the way: sent %d bytes %.20x, got back %d bytes %.20x", len(sent), sent, len(got), got)
	}
}

// finish closes the client's side and returns how the stream ended.
func finish(t *testing.T, s grpc.ClientStream) error {
	t.Helper()
	if err := s.CloseSend(); err != nil {
		t.Fatal(err)
	}
	var got []byte
	return s.RecvMsg(&got)
}

func rangeRequest(t *testing.T) []byte {
	t.Helper()
	b, err := proto.Marshal(&pb.RangeRequest{Key: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPassesBytesOnUnchangedAndLogsTheShape(t *testing.T) {
	var log syncBuffer
	stream, _ := open(context.Background(), t, serve(t, standIn(echo)), &log)
	s := stream()
	// Field 1000 is unknown to RangeRequest: a proxy that re-encoded the message could lose or move it.
	roundTrip(t, s, append([]byte{0xc0, 0x3e, 0x01}, rangeRequest(t)...))
	roundTrip(t, s, []byte{}) // a message with every field at its default has no bytes at all
	if err := finish(t, s); err != io.EOF {
		t.Errorf("want a clean end, got %v", err)
	}
	if log.String() != strings.Repeat("KV/Range one-key\n", 2) {
		t.Errorf("log: %q", log.String())
	}
}

func TestPassesHeadersTrailersAndStatusOn(t *testing.T) {
	failure, err := status.New(codes.OutOfRange, "from the store").WithDetails(&pb.ResponseHeader{Revision: 7})
	if err != nil {
		t.Fatal(err)
	}
	// A stream can end cleanly or with an error. A clean end has no status, and the client reads EOF.
	for name, want := range map[string]*status.Status{"a clean end": nil, "an error": failure} {
		t.Run(name, func(t *testing.T) { passesHeadersTrailersAndStatusOn(t, want) })
	}
}

func passesHeadersTrailersAndStatusOn(t *testing.T, want *status.Status) {
	store := standIn(func(_ any, s grpc.ServerStream) error {
		md, _ := metadata.FromIncomingContext(s.Context())
		// The store answers with what it was told, so the client can see that it arrived.
		if err := s.SetHeader(metadata.MD{"store-header": md.Get("client-header")}); err != nil {
			return err
		}
		s.SetTrailer(metadata.Pairs("store-trailer", "t"))
		if err := echo(nil, s); err != nil {
			return err
		}
		return want.Err()
	})
	ctx := metadata.AppendToOutgoingContext(context.Background(), "client-header", "c")
	stream, _ := open(ctx, t, serve(t, store), io.Discard)
	s := stream()
	roundTrip(t, s, rangeRequest(t))
	if err := finish(t, s); want == nil && err != io.EOF {
		t.Errorf("want a clean end, got %v", err)
	} else if want != nil && !proto.Equal(status.Convert(err).Proto(), want.Proto()) {
		t.Errorf("status changed on the way: %v", status.Convert(err).Proto())
	}
	header, err := s.Header()
	if err != nil || !slices.Equal(header.Get("store-header"), []string{"c"}) {
		t.Errorf("header lost on the way: %v %v", header, err)
	}
	if trailer := s.Trailer(); !slices.Equal(trailer.Get("store-trailer"), []string{"t"}) {
		t.Errorf("trailer lost on the way: %v", trailer)
	}
}

func TestTellsEtcdWhenTheClientGoesAway(t *testing.T) {
	gone := make(chan struct{})
	store := standIn(func(_ any, s grpc.ServerStream) error {
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			return err
		}
		if err := s.SendMsg(&m); err != nil {
			return err
		}
		<-s.Context().Done()
		close(gone)
		return nil
	})
	stream, leave := open(context.Background(), t, serve(t, store), io.Discard)
	roundTrip(t, stream(), rangeRequest(t))
	leave()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the store still has the stream of a client that left")
	}
}

func TestEndsWithAnErrorWhenEtcdGoesAwayMidStream(t *testing.T) {
	store := standIn(echo)
	stream, _ := open(context.Background(), t, serve(t, store), io.Discard)
	s := stream()
	roundTrip(t, s, rangeRequest(t))
	store.Stop()
	var got []byte
	if err := s.RecvMsg(&got); status.Code(err) != codes.Unavailable {
		t.Errorf("want Unavailable, got %v", err)
	}
}

func TestSaysWhenEtcdCannotBeReached(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := l.Addr().String()
	l.Close()
	stream, _ := open(context.Background(), t, nobody, io.Discard)
	var got []byte
	if err := stream().RecvMsg(&got); status.Code(err) != codes.Unavailable {
		t.Errorf("want Unavailable, got %v", err)
	}
}

func TestPassesMessagesOver4MBBothWays(t *testing.T) {
	stream, _ := open(context.Background(), t, serve(t, standIn(echo)), io.Discard)
	big, err := proto.Marshal(&pb.RangeRequest{Key: bytes.Repeat([]byte("k"), 5<<20)})
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, stream(), big)
}

func TestCarriesTwoStreamsAtOnce(t *testing.T) {
	var log syncBuffer
	stream, _ := open(context.Background(), t, serve(t, standIn(echo)), &log)
	a, b := stream(), stream()
	// Both stay open while they take turns, so neither can wait for the other to end.
	for _, s := range []grpc.ClientStream{a, b, a, b} {
		sent := rangeRequest(t)
		if s == b {
			sent = append([]byte{0xc0, 0x3e, 0x01}, sent...)
		}
		roundTrip(t, s, sent)
	}
	for _, s := range []grpc.ClientStream{b, a} {
		if err := finish(t, s); err != io.EOF {
			t.Errorf("want a clean end, got %v", err)
		}
	}
	if want := strings.Repeat("KV/Range one-key\n", 4); log.String() != want {
		t.Errorf("log: %q", log.String())
	}
}

type brokenLog struct{}

func (brokenLog) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

// The proxy stops the whole program here, so the test runs it in a program of its own.
func TestStopsWhenTheRequestLogCannotBeWritten(t *testing.T) {
	if os.Getenv("MINUS_BROKEN_LOG") != "" {
		stream, _ := open(context.Background(), t, serve(t, standIn(echo)), brokenLog{})
		roundTrip(t, stream(), rangeRequest(t))
		return
	}
	child := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), "MINUS_BROKEN_LOG=1")
	out, err := child.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "writing the request log") {
		t.Errorf("want the program to stop and say why, got %v:\n%s", err, out)
	}
}
