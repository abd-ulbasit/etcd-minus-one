package clusterrun

// Our stops: what is asked before and after them, and a program that fails once.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// restarting is a client that can restart the programs of the fake.
func restarting(t *testing.T) (*fakeNode, *Client) {
	t.Helper()
	f, c := whole(t)
	f.addPod("keep")
	f.maps["ghost"] = f.object("ConfigMap", "ghost", nil)
	c.Out, f.out = newOut(t)
	c.Dir, c.RunID = t.TempDir(), "r1"
	file, err := os.Create(filepath.Join(c.Dir, "metrics.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	c.Metrics, err = record.NewWriter(file, record.MetricsFile,
		record.Run{ID: "r1", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	client, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return f, client
}

func TestACallThatFailsOnceIsTriedAgain(t *testing.T) {
	for _, last := range []string{"ps -a -o json", "stop -t 70 c-kube-apiserver", "logs c-kube-apiserver"} {
		t.Run(last, func(t *testing.T) {
			f, c := restarting(t)
			c.config.Execute = failing(f, 1, last)
			old, _, err := c.restartAPIServer(context.Background())
			if err == nil {
				err = c.saveLogs(context.Background(), old)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(c.config.Dir, "apiserver-1.log"))
			if err != nil || strings.Count(string(got), "\n") != 2 {
				t.Errorf("%q, %v", got, err)
			}
		})
		t.Run(last+", every time", func(t *testing.T) {
			f, c := restarting(t)
			c.config.Execute = failing(f, 1000, last)
			old, _, err := c.restartAPIServer(context.Background())
			if err == nil {
				err = c.saveLogs(context.Background(), old)
			}
			if err == nil {
				t.Fatal("no error")
			}
		})
	}
}

// An API server that does not run when we come to stop it has ended by itself.
func TestNoStopOfAnAPIServerThatHasEnded(t *testing.T) {
	f, c := restarting(t)
	ended := statics()
	ended[0].state = "CONTAINER_EXITED"
	f.put("ps.json", psJSON(ended))
	_, _, err := c.restartAPIServer(context.Background())
	if err == nil || !strings.Contains(err.Error(), "does not run before our stop") {
		t.Fatalf("error %v", err)
	}
	if slices.ContainsFunc(f.log(), func(l string) bool { return strings.Contains(l, " stop ") }) {
		t.Error("it was stopped")
	}
}

// A real stop takes a minute, so its command needs more than the grace of the API server.
func TestTheStopHasTime(t *testing.T) {
	f, c := restarting(t)
	var limit time.Duration
	c.config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
		if slices.Contains(args, "stop") {
			deadline, _ := ctx.Deadline()
			limit = time.Until(deadline)
			f.sleep(ctx, time.Minute)
		}
		return f.execute(ctx, out, said, name, args...)
	}
	if _, _, err := c.restartAPIServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if limit <= 70*time.Second {
		t.Errorf("the command that stops has %s", limit)
	}
}

// The same for a step: it starts before the stop and is ready after the last answer.
func TestTheTimesOfAStep(t *testing.T) {
	f, c := restarting(t)
	var stopped, answered int64
	f.fault = func(string, http.ResponseWriter) bool { answered = f.time(); return false }
	c.config.Execute = func(ctx context.Context, o, e io.Writer, name string, args ...string) error {
		if slices.Contains(args, "stop") {
			stopped = f.time()
		}
		return f.execute(ctx, o, e, name, args...)
	}
	_, ready, err := c.restartAPIServer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lines := f.stepsOf(t, c)
	if len(lines) != 1 || lines[0].Start >= stopped || lines[0].Ready <= answered || ready != lines[0].Ready {
		t.Errorf("stopped at %d, last answer at %d: %+v", stopped, answered, lines)
	}
}

// The API server is ready when a get and a list of every kind succeed, not when the Pods do.
func TestReadyWantsEveryKind(t *testing.T) {
	for _, late := range []string{"configmaps", "GET "} {
		t.Run(late, func(t *testing.T) { checkReadyWaitsFor(t, late) })
	}
}

// checkReadyWaitsFor restarts an API server on which what is named comes back last.
func checkReadyWaitsFor(t *testing.T, late string) {
	f, c := restarting(t)
	var back int64 // when it comes back
	f.fault = func(what string, w http.ResponseWriter) bool {
		if !strings.Contains(what, late) {
			return false
		}
		if back == 0 {
			back = f.time() + 5_000_000
		}
		if f.time() < back {
			reply(w, 503, map[string]any{"kind": "Status", "message": "not yet"})
			return true
		}
		return false
	}
	_, ready, err := c.restartAPIServer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if back == 0 || ready < back {
		t.Errorf("ready at %d, and what was late at %d", ready, back)
	}
}

// Whole runs go through no process. The stop and the logs do here: crictl gets its arguments and
// says the log on standard error.
func TestStopAndLogsWithAProgram(t *testing.T) {
	f, c := restarting(t)
	f.programs()
	c.config.Execute = execute
	ctx := context.Background()
	old, _, err := c.restartAPIServer(ctx)
	if err == nil {
		err = c.saveLogs(ctx, old)
	}
	if err != nil {
		t.Fatal(err)
	}
	ended, err := os.ReadFile(filepath.Join(f.dir, "ended"))
	if err != nil || string(ended) != "by itself\n" {
		t.Errorf("the API server ended %q, %v", ended, err)
	}
	got, err := os.ReadFile(filepath.Join(c.config.Dir, "apiserver-1.log"))
	if err != nil || !strings.Contains(string(got), "the log of c-kube-apiserver") {
		t.Errorf("%q, %v", got, err)
	}
}

// stepsOf ends the file of the client and gives its step lines.
func (f *fakeNode) stepsOf(t *testing.T, c *Client) []record.Step {
	t.Helper()
	if err := c.config.Out.End(); err != nil {
		t.Fatal(err)
	}
	cluster, err := record.ReadCluster(f.out)
	if err != nil {
		t.Fatal(err)
	}
	var all []record.Step
	for _, line := range cluster.Lines {
		if s, ok := line.(record.Step); ok {
			all = append(all, s)
		}
	}
	return all
}

// A step starts before the first try of the stop: that one may have stopped the program.
func TestAStepStartsBeforeItsFirstTry(t *testing.T) {
	f, c := restarting(t)
	var first int64
	c.config.Execute = func(ctx context.Context, o, e io.Writer, name string, args ...string) error {
		if slices.Contains(args, "stop") && first == 0 {
			first = f.time()
			return errors.New("context deadline exceeded")
		}
		return f.execute(ctx, o, e, name, args...)
	}
	if _, _, err := c.restartAPIServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if lines := f.stepsOf(t, c); len(lines) != 1 || first == 0 || lines[0].Start >= first {
		t.Errorf("the first try at %d: %+v", first, lines)
	}
}
