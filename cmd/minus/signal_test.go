package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fakeetcd"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// startChild runs main in a program of its own, in front of a scripted etcd, with a watch open
// through it. It returns the program and the path of its message log.
func startChild(ctx context.Context, t *testing.T) (*exec.Cmd, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "minus.jsonl")
	args := []string{"minus", "-listen", "127.0.0.1:0", "-etcd", fakeetcd.Start(t).Addr(),
		"-requests", filepath.Join(dir, "requests.log"), "-log", log, "-run", "r1", "-part", "A"}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunsAsAChild$")
	child.Env = append(os.Environ(), "MINUS_ARGS="+strings.Join(args, "\n"))
	stderr, err := child.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	said, err := bufio.NewReader(stderr).ReadString('\n')
	_, addr, found := strings.Cut(strings.TrimSpace(said), "listening on ")
	if err != nil || !found {
		t.Fatalf("want the address minus listens on, got %q %v", said, err)
	}
	client, err := clientv3.New(clientv3.Config{Endpoints: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	if first := <-client.Watch(ctx, "a", clientv3.WithCreatedNotify()); !first.Created {
		t.Fatalf("watch: %v", first.Err())
	}
	return child, log
}

func TestRunsAsAChild(t *testing.T) {
	if args := os.Getenv("MINUS_ARGS"); args != "" {
		os.Args = strings.Split(args, "\n")
		main()
	}
}

// The API server keeps its watches open, so minus must not wait for the client to leave.
func TestFinishesTheLogOnSIGTERM(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child, path := startChild(ctx, t)
	if err := child.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("want minus to end cleanly, got %v", err)
	}
	log, err := record.ReadLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if log.Run.ID != "r1" || log.Run.Commit == "" || len(log.Messages()) != 2 {
		t.Errorf("run line %+v, %d messages", log.Run, len(log.Messages()))
	}
	if _, closed := log.Lines[len(log.Lines)-1].(record.Close); !closed {
		t.Errorf("the open stream got no close line: %+v", log.Lines)
	}
}

func TestAKilledMinusLeavesALogThatIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child, path := startChild(ctx, t)
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	child.Wait() // it says "killed"
	if _, err := record.ReadLog(path); err == nil || !strings.Contains(err.Error(), "no end line") {
		t.Errorf("want the log refused for its missing end line, got %v", err)
	}
}
