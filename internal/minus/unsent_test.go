package minus

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Both sides of a stream that gRPC takes nothing from. Only the calls used here are there.
type deadClient struct{ grpc.ServerStream }

func (deadClient) Context() context.Context { return context.Background() }
func (deadClient) SendMsg(any) error        { return io.ErrClosedPipe }

type deadEtcd struct{ grpc.ClientStream }

func (deadEtcd) SendMsg(any) error { return io.ErrClosedPipe }

// A message that gRPC refused never left, whatever was meant to happen to it.
func TestDoesNotLogAsSentWhatGRPCRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "minus.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer, err := record.NewWriter(file, record.MinusFile,
		record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}})
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{messages: messageLog{out: writer, clock: record.NewClock()}}
	p.messages.open(watchMethod, 0) // the log refuses a message of a stream that was never opened
	s := &stream{proxy: p, client: deadClient{}, etcd: deadEtcd{}}

	if s.sendRequest(p.messages.received(1, requestSide, 1, time.Now(), []byte("q"))) {
		t.Error("want no more requests after one that etcd did not take")
	}
	queue := make(chan message, 1)
	// Part of it was to be cut. Nothing left, so the flag cut nothing from anything that was sent.
	cut := []breaks.Out{{Bytes: []byte("a"), Did: record.DidHid}}
	queue <- p.messages.received(1, responseSide, 1, time.Now(), []byte("ab")).decided(cut)
	close(queue)
	if err := s.answersToClient(queue); err != io.ErrClosedPipe {
		t.Errorf("want the error of the send, got %v", err)
	}

	if err := writer.End(); err != nil {
		t.Fatal(err)
	}
	log, err := record.ReadLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Messages()) != 2 {
		t.Fatalf("want a line for each, got %+v", log.Messages())
	}
	for _, m := range log.Messages() {
		if m.TOut != 0 || m.HashOut != "" || m.Did != record.DidNothing {
			t.Errorf("logged as sent: %+v", m)
		}
	}
}
