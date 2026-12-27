package main

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/minus"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// An end line says that nothing is missing. After a failed Serve that is not so.
func TestWritesNoEndLineWhenServingFails(t *testing.T) {
	o := options{log: filepath.Join(t.TempDir(), "minus.jsonl"), run: "r1", part: record.PartA}
	messages, err := createLog(o)
	if err != nil {
		t.Fatal(err)
	}
	server, err := minus.New(minus.Options{Etcd: "127.0.0.1:1", Requests: io.Discard, Log: messages})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close() // so that Serve fails at once
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := serve(ctx, o, server, listener, messages); err == nil || !strings.Contains(err.Error(), "serving on") {
		t.Errorf("want the failure of Serve, got %v", err)
	}
	if _, err := record.ReadLog(o.log); err == nil || !strings.Contains(err.Error(), "no end line") {
		t.Errorf("want the log refused for its missing end line, got %v", err)
	}
}

// filling is a file that takes writes until it is full.
type filling struct{ full bool }

func (f *filling) Write(p []byte) (int, error) {
	if f.full {
		return 0, io.ErrShortWrite
	}
	return len(p), nil
}

// minus must not end as if all were well when the end line is not in the log.
func TestSaysWhenTheEndLineCannotBeWritten(t *testing.T) {
	file := &filling{}
	run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}}
	messages, err := record.NewWriter(file, record.MinusFile, run)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	stopped, stop := context.WithCancel(context.Background())
	stop()
	file.full = true
	err = serve(stopped, options{log: "minus.jsonl"}, grpc.NewServer(), listener, messages)
	if err == nil || !strings.Contains(err.Error(), "finishing the message log minus.jsonl") {
		t.Errorf("want the failure to write the end line, got %v", err)
	}
}

// Go's flag package stops at the first argument that is not a flag, so every flag after it would be
// left at its default without a word. main ends the program, so it runs in a program of its own.
func TestRefusesArgumentsItWouldIgnore(t *testing.T) {
	if requests := os.Getenv("MINUS_REQUESTS"); requests != "" {
		os.Args = []string{"minus", "-listen", "127.0.0.1:0", "-requests", requests, "stray", "-etcd", "127.0.0.1:1"}
		main()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), "MINUS_REQUESTS="+filepath.Join(t.TempDir(), "requests.log"))
	out, err := child.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("minus started and kept running")
	}
	if err == nil || !strings.Contains(string(out), "stray -etcd 127.0.0.1:1") {
		t.Errorf("want minus to stop and name what it did not read, got %v:\n%s", err, out)
	}
}
