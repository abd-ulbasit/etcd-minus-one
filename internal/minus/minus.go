// Package minus is a gRPC proxy between a client and etcd. It passes every message on unchanged
// unless its one flag says otherwise, and asks etcd nothing on its own unless the flag says so. It
// writes one line per request of the client that says its kind and shape, never a key or a stored
// value, and a message log: what it got, what it sent on, what it asked, and what the flag did.
//
// It exists to be the one place that stands between the two, so that one promise can be broken there.
// It only receives, asks package breaks, waits, sends and logs. If it changed, dropped or reordered a
// message on its own, or logged something it did not do, every result built on it would be about the
// proxy and not about etcd.
package minus

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/shape"
)

// HoldLimit is the longest minus keeps a message back. internal/fired refuses a run with a longer
// wait, so a program that would go past it stops there instead.
const HoldLimit = 3 * time.Second

// longestHold is HoldLimit, unless a test sets another. A flag whose delay reaches it may hold that
// much longer: cmd/minus refuses such a delay, so only a test gives one.
func longestHold(set time.Duration, b *breaks.Break) time.Duration {
	if set == 0 {
		set = HoldLimit
	}
	if b != nil && b.Late() >= set {
		set += b.Late()
	}
	return set
}

// rawCodec hands messages over as the bytes that came off the wire, so nothing is re-encoded.
type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error) { return *v.(*[]byte), nil }
func (rawCodec) Unmarshal(data []byte, v any) error {
	*v.(*[]byte) = append([]byte(nil), data...)
	return nil
}
func (rawCodec) Name() string { return "proto" }

type proxy struct {
	etcd     *grpc.ClientConn
	breaker  *breaks.Break // nil: no flag
	messages messageLog
	limit    time.Duration // see longestHold

	mu       sync.Mutex
	requests io.Writer
}

func (p *proxy) shapeOf(method string, request []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := fmt.Fprintln(p.requests, shape.Of(method, request))
	return err
}

// forward carries one call, unary or streaming, and logs its start and its end.
func (p *proxy) forward(_ any, client grpc.ServerStream) error {
	method, ok := grpc.MethodFromServerStream(client)
	if !ok {
		return errors.New("call without a method name")
	}
	s := &stream{proxy: p, id: p.messages.open(method, 0), method: method, client: client}
	err := p.relay(s)
	p.messages.close(s.id, err, s.ending())
	return err
}

// Options says what the proxy stands in front of and what it does.
type Options struct {
	Etcd     string
	Requests io.Writer      // one line per request: its kind and shape
	Log      *record.Writer // the message log, or nil for none. The caller writes its end line.
	Break    *breaks.Break  // the flag, or nil for none
	Format2  bool           // Log is of format 2: its run line says so

	dial  []grpc.DialOption // for tests that need to see what is read from etcd
	limit time.Duration     // for tests that must not meet the limit, or meet a short one. 0: HoldLimit
}

// New builds the proxy. If a log cannot be written, or the flag meets a response it cannot judge,
// it ends the program. Stop on the server returns once every stream has its close line.
func New(o Options) (*grpc.Server, error) {
	conn, err := grpc.NewClient(o.Etcd, append(o.dial,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{}), grpc.MaxCallRecvMsgSize(math.MaxInt32)))...)
	if err != nil {
		return nil, fmt.Errorf("connecting to etcd at %s: %w", o.Etcd, err)
	}
	p := &proxy{etcd: conn, breaker: o.Break, requests: o.Requests, messages: messageLog{out: o.Log, clock: record.NewClock(), format2: o.Format2},
		limit: longestHold(o.limit, o.Break)}
	return grpc.NewServer(
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(p.forward),
		grpc.MaxRecvMsgSize(math.MaxInt32),
		grpc.WaitForHandlers(true), // so that the end line is written after every close line
		// etcd allows a ping every 5 seconds. The gRPC default would cut off a client that etcd accepts.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second}),
	), nil
}
