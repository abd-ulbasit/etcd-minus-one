package minus

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"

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
	run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Setting: &record.Setting{}}
	writer, err := record.NewWriter(file, record.MinusFile, run)
	if err != nil {
		t.Fatal(err)
	}
	return &proxy{messages: messageLog{out: writer, clock: record.NewClock()}}, func() record.Log {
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

// did_it_fire will read the delay of the twin from t_in and t_out. Planned times must not stand in.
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

type acceptingEtcd struct{ grpc.ClientStream }

func (acceptingEtcd) SendMsg(any) error { return nil }

func TestSendsAndLogsNoRequestOnceTheStreamIsOver(t *testing.T) {
	p, finished := bare(t)
	s := &stream{proxy: p, etcd: acceptingEtcd{}, over: true}
	if s.sendRequest(p.messages.received(1, requestSide, 1, time.Now(), []byte("a"))) {
		t.Error("the request was sent")
	}
	if lines := finished().Lines; len(lines) != 0 {
		t.Errorf("lines after the close line: %+v", lines)
	}
}
