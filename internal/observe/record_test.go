package observe

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func setup(t *testing.T, c *cluster) Setup {
	return Setup{Server: c.server.URL, PKI: writePKI(t, c.server), Out: filepath.Join(t.TempDir(), "new"),
		Run: record.Run{ID: "r7", Part: record.PartB, Commit: "abc"}, Schedule: short, Work: Work{RestartCommand: c.restartCommand()}}
}

func TestRecordWritesTwoWholeFiles(t *testing.T) {
	s := setup(t, newCluster(t))
	if err := Record(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	o, err := record.ReadObservation(filepath.Join(s.Out, "observation.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := record.ReadMetrics(filepath.Join(s.Out, "metrics.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Run.Format != record.Format2 || m.Run.Format != record.Format2 {
		t.Errorf("formats %d and %d, want 2", o.Run.Format, m.Run.Format)
	}
	if o.Run.ID != "r7" || m.Run.ID != "r7" || o.Run.Commit != "abc" || len(o.Lines) == 0 || len(m.Lines) == 0 {
		t.Errorf("%+v %+v", o.Run, m.Run)
	}
}

// A run that stopped must not be judged, so neither file gets its end line.
func TestAFailedRunHasNoEndLine(t *testing.T) {
	s := setup(t, newCluster(t))
	s.RestartCommand = "false"
	if err := Record(context.Background(), s); err == nil {
		t.Fatal("no error")
	}
	if _, err := record.ReadObservation(filepath.Join(s.Out, "observation.jsonl")); err == nil {
		t.Error("observation.jsonl passes as whole")
	}
	if _, err := record.ReadMetrics(filepath.Join(s.Out, "metrics.jsonl")); err == nil {
		t.Error("metrics.jsonl passes as whole")
	}
}

// The files of an earlier run are not overwritten.
func TestRecordRefuses(t *testing.T) {
	c := newCluster(t)
	s := setup(t, c)
	if err := Record(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	noPKI, noID, blocked := setup(t, c), setup(t, c), setup(t, c)
	noPKI.PKI, noID.Run.ID = t.TempDir(), ""
	blocked.Out = filepath.Join(s.Out, "observation.jsonl")
	for name, c := range map[string]struct {
		setup Setup
		says  string
	}{
		"an earlier run": {s, "observation.jsonl"},
		"no certificate": {noPKI, "ca.crt"},
		"no run ID":      {noID, "run is empty"},
		"out is a file":  {blocked, "not a directory"},
	} {
		if err := Record(context.Background(), c.setup); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: error %v, want %q in it", name, err, c.says)
		}
	}
}
