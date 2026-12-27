package minus

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// asked closes its channel when the proxy asks etcd for answer n of a stream. By then it has decided
// about every earlier one and queued it, so a test need not sleep and hope.
func asked(n int) (grpc.DialOption, <-chan struct{}) {
	reached := make(chan struct{})
	return grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, conn *grpc.ClientConn,
		method string, streamer grpc.Streamer, options ...grpc.CallOption) (grpc.ClientStream, error) {
		s, err := streamer(ctx, desc, conn, method, options...)
		return &counted{ClientStream: s, left: n, reached: reached}, err
	}), reached
}

type counted struct {
	grpc.ClientStream
	left    int
	reached chan struct{}
}

func (c *counted) RecvMsg(m any) error {
	if c.left--; c.left == 0 {
		close(c.reached)
	}
	return c.ClientStream.RecvMsg(m)
}

func await(t *testing.T, reached <-chan struct{}) {
	t.Helper()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("the proxy did not read on")
	}
}

// awaitClose waits until the log has a close line.
func (p *logged) awaitClose(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		data, err := os.ReadFile(p.path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(`{"kind":"close",`)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the stream did not end")
		}
	}
}

// If reading stopped behind a held change, later answers would get a t_in from after its release,
// and the log would blame etcd for a delay that minus made.
func TestReadingGoesOnBehindAHeldChange(t *testing.T) {
	sent := [][]byte{response(t, gone)}
	for range 100 {
		sent = append(sent, response(t, later))
	}
	tap, all := asked(len(sent) + 1)
	p := start(t, answers(t, nil, sent...), time.Hour, tap)
	call(context.Background(), t, p.addr, rawWatch, nil)
	await(t, all) // while the first is still held
	responses := 0
	for _, m := range p.finished(t).Messages() {
		if m.Dir == record.DirResponse {
			responses++
		}
	}
	if responses != len(sent) {
		t.Errorf("%d answers in the log, want %d", responses, len(sent))
	}
}

// bare is a proxy that only has a message log, for calling one side of a stream by itself.
func bare(t *testing.T) (*proxy, func() record.Log) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "minus.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}}
	writer, err := record.NewWriter(file, record.MinusFile, run)
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{messages: messageLog{out: writer, clock: record.NewClock()}}
	p.messages.open(watchMethod, 0) // the log refuses a message of a stream that was never opened
	return p, func() record.Log {
		if err := writer.End(); err != nil {
			t.Fatal(err)
		}
		log, err := record.ReadLog(path)
		if err != nil {
			t.Fatal(err)
		}
		return log
	}
}

// slowClient takes a while to accept a message, so planned and real leaving times differ.
type slowClient struct {
	grpc.ServerStream
	accepted time.Time
}

func (c *slowClient) SendMsg(any) error {
	time.Sleep(50 * time.Millisecond)
	c.accepted = time.Now()
	return nil
}

// internal/fired reads the delay of the twin from t_in and t_out. Planned times must not stand in.
func TestLogsWhenAMessageReallyCameAndLeft(t *testing.T) {
	p, finished := bare(t)
	client := &slowClient{}
	came := time.Now()
	queue := make(chan message, 1)
	queue <- p.messages.received(1, responseSide, 1, came, []byte("a")) // due at once
	close(queue)
	if err := (&stream{proxy: p, client: client}).answersToClient(queue); err != nil {
		t.Fatal(err)
	}
	m := finished().Messages()[0]
	if m.TIn != p.messages.clock.At(came) || m.TOut < p.messages.clock.At(client.accepted) {
		t.Errorf("came at %d and accepted at %d, logged %d and %d",
			p.messages.clock.At(came), p.messages.clock.At(client.accepted), m.TIn, m.TOut)
	}
}

// quietClient has no request to send, and takes whatever the end of a stream sets on it.
type quietClient struct{ grpc.ServerStream }

func (quietClient) Context() context.Context    { return context.Background() }
func (quietClient) RecvMsg(any) error           { return io.EOF }
func (quietClient) SetHeader(metadata.MD) error { return nil }
func (quietClient) SetTrailer(metadata.MD)      {}

func TestSendsAndLogsNoRequestOnceTheStreamIsOver(t *testing.T) {
	p, finished := bare(t)
	over := serve(t, standIn(func(any, grpc.ServerStream) error { return nil }))
	conn, err := grpc.NewClient(over, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	p.etcd = conn
	s := &stream{proxy: p, method: method, client: quietClient{}}
	if err := p.relay(s); err != nil {
		t.Fatal(err)
	}
	// A request that was still on its way when the stream ended.
	if s.sendRequest(p.messages.received(1, requestSide, 1, time.Now(), []byte("a"))) {
		t.Error("the request was sent")
	}
	if lines := finished().Lines[1:]; len(lines) != 0 { // the first is the open line of bare
		t.Errorf("lines after the close line: %+v", lines)
	}
}

// numberedEtcd answers left times and then ends.
type numberedEtcd struct {
	grpc.ClientStream
	left int
}

func (*numberedEtcd) Header() (metadata.MD, error) { return nil, nil }
func (e *numberedEtcd) RecvMsg(any) error {
	if e.left--; e.left < 0 {
		return io.EOF
	}
	return nil
}

// A full queue with nothing held is a slow client. etcd waits for it, and minus goes on.
func TestWaitsForASlowClientWhenNothingIsHeld(t *testing.T) {
	p, _ := bare(t)
	const sent = 20
	queue := make(chan message, 1)
	go (&stream{proxy: p, etcd: &numberedEtcd{left: sent}}).answersFromEtcd(queue)
	got := 0
	for range queue {
		got++
		time.Sleep(time.Millisecond) // slower than the reading, so the queue is full
	}
	if got != sent {
		t.Errorf("%d answers came through, want %d", got, sent)
	}
}
