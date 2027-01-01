package clusterrun

// The files of a whole run: when they get their end line.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A failed read of /metrics is due again after the next round, and a good one clears it. Only the
// one just before the stop of the API server must be good, and the last.
func TestFailedReadsOfMetrics(t *testing.T) {
	for name, c := range map[string]struct {
		fail     func(f *fakeNode, read int) bool
		complete bool
	}{
		"one, early":                 {func(_ *fakeNode, read int) bool { return read == 2 }, true},
		"all before the stop":        {func(f *fakeNode, _ int) bool { return !f.exists("ended") }, false},
		"all after the last restart": {func(f *fakeNode, _ int) bool { return f.life.restarted }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f, config := whole(t)
			f.life.failMetrics = func(read int) bool { return c.fail(f, read) }
			err := play(config)
			if (err == nil) != c.complete {
				t.Errorf("error %v", err)
			}
			if _, err := record.ReadCluster(filepath.Join(config.Dir, "cluster.jsonl")); err != nil {
				t.Error(err)
			}
			if _, err := record.ReadMetrics(filepath.Join(config.Dir, "metrics.jsonl")); (err == nil) != c.complete {
				t.Errorf("metrics.jsonl: %v", err)
			}
			if name == "one, early" {
				if apart := f.life.reads[2] - f.life.reads[1]; apart > 2*every.Microseconds() {
					t.Errorf("read again %d us after the one that failed", apart)
				}
			}
		})
	}
}

// A read of /metrics that fails leaves that file without its end line, and no other.
func TestMetricsThatCannotBeRead(t *testing.T) {
	f, c := whole(t)
	f.life.noMetrics = true
	err := play(hurried(f, c))
	if err == nil || !strings.Contains(err.Error(), "reading /metrics") {
		t.Fatalf("error %v", err)
	}
	if _, err := record.ReadCluster(filepath.Join(c.Dir, "cluster.jsonl")); err != nil {
		t.Error(err)
	}
	if _, err := record.ReadMetrics(filepath.Join(c.Dir, "metrics.jsonl")); err == nil {
		t.Error("metrics.jsonl has its end line")
	}
}

// Nothing of an earlier run is overwritten.
func TestFilesOfAnEarlierRun(t *testing.T) {
	for _, name := range []string{"cluster.jsonl", "metrics.jsonl"} {
		_, c := whole(t)
		if err := os.MkdirAll(c.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(c.Dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := play(c); err == nil || !strings.Contains(err.Error(), "file exists") {
			t.Errorf("%s: %v", name, err)
		}
		if got, _ := os.ReadFile(filepath.Join(c.Dir, name)); string(got) != "old" {
			t.Errorf("%s was overwritten: %q", name, got)
		}
	}
}

// A run that was stopped from outside has files without an end line, also when it was stopped
// after the last thing it does.
func TestASignalAtTheVeryEnd(t *testing.T) {
	f, c := whole(t)
	ctx, cancel := context.WithCancel(context.Background())
	now := c.Now
	// The first time that is read after the server has the last write is the end of that request.
	c.Now = func() int64 {
		f.mu.Lock()
		written := len(f.bodies) == 4
		f.mu.Unlock()
		if written {
			cancel()
		}
		return now()
	}
	err := Record(ctx, c, record.Run{ID: "r1", Part: record.PartB, Commit: "c"}, quick)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	for _, name := range []string{"cluster.jsonl", "metrics.jsonl"} {
		data, err := os.ReadFile(filepath.Join(c.Dir, name))
		if err != nil || strings.Contains(string(data), `"kind":"end"`) {
			t.Errorf("%s has its end line, %v", name, err)
		}
	}
}
