package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fakeetcd"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// child is main running in a program of its own, in front of a scripted etcd, with a watch open
// through it.
type child struct {
	*exec.Cmd
	log    string // the path of its message log
	etcd   *fakeetcd.Server
	client *clientv3.Client
}

func startChild(ctx context.Context, t *testing.T, more ...string) child {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "minus.jsonl")
	etcd := fakeetcd.Start(t)
	args := []string{"minus", "-listen", "127.0.0.1:0", "-etcd", etcd.Addr(),
		"-requests", filepath.Join(dir, "requests.log"), "-log", log, "-run", "r1", "-part", "A"}
	args = append(args, more...)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunsAsAChild$")
	cmd.Env = append(os.Environ(), "MINUS_ARGS="+strings.Join(args, "\n"))
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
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
	return child{cmd, log, etcd, client}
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
	child := startChild(ctx, t)
	path := child.log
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
	child := startChild(ctx, t)
	path := child.log
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	child.Wait() // it says "killed"
	if _, err := record.ReadLog(path); err == nil || !strings.Contains(err.Error(), "no end line") {
		t.Errorf("want the log refused for its missing end line, got %v", err)
	}
}

// The flag on the command line must be the one the proxy acts on, not only the one the log names.
func TestPutsItsFlagInTheProxy(t *testing.T) {
	const keep, ghost = "/registry/configmaps/default/keep", "/registry/configmaps/default/ghost"
	cases := map[string]struct {
		more []string
		got  []string
		did  string
		late time.Duration
	}{
		"break": {nil, []string{"PUT " + ghost, "PUT " + keep}, record.DidHid, 0},
		"twin": {[]string{"-late", "200ms"}, []string{"PUT " + ghost, "DELETE " + ghost, "PUT " + keep},
			record.DidHeld, 200 * time.Millisecond},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			child := startChild(ctx, t, append([]string{"-skip-change", "DELETE:" + ghost}, c.more...)...)
			responses := child.client.Watch(ctx, "/registry/", clientv3.WithPrefix(), clientv3.WithCreatedNotify())
			if first := <-responses; !first.Created {
				t.Fatalf("watch: %v", first.Err())
			}
			child.etcd.Write("PUT", ghost)
			child.etcd.Write("DELETE", ghost)
			child.etcd.Write("PUT", keep)
			child.etcd.Send(ghost)
			child.etcd.Send(ghost)
			child.etcd.Send(keep)
			if got := changesUpTo(t, responses, "PUT "+keep); !slices.Equal(got, c.got) {
				t.Errorf("the client got %q, want %q", got, c.got)
			}
			checkDid(t, child, c.did, c.late)
		})
	}
}

// changesUpTo reads a watch until the change last, and returns them all as "TYPE key".
func changesUpTo(t *testing.T, responses clientv3.WatchChan, last string) (got []string) {
	t.Helper()
	for response := range responses {
		for _, e := range response.Events {
			got = append(got, e.Type.String()+" "+string(e.Kv.Key))
		}
		if len(got) > 0 && got[len(got)-1] == last {
			return got
		}
	}
	t.Fatalf("the watch ended after %q", got)
	return nil
}

// checkDid stops minus and wants the flag to have done one thing, to one message, for at least late.
func checkDid(t *testing.T, child child, want string, late time.Duration) {
	t.Helper()
	if err := child.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("want minus to end cleanly, got %v", err)
	}
	log, err := record.ReadLog(child.log)
	if err != nil {
		t.Fatal(err)
	}
	var did []string
	for _, m := range log.Messages() {
		if m.Did == record.DidNothing {
			continue
		}
		did = append(did, m.Did)
		if m.Did == record.DidHeld && time.Duration(m.TOut-m.TIn)*time.Microsecond < late {
			t.Errorf("held for less than %v: %+v", late, m)
		}
	}
	if !slices.Equal(did, []string{want}) {
		t.Errorf("the log says the flag did %q, want %q", did, want)
	}
}
