// Package situation says, from the log of minus and the audit log of the API server, whether the
// situation of a cluster row really occurred, and lists the confirmed writes of the run. It exists
// because a run in which the situation did not occur looks like a cluster that survived it, and two
// programs that saw the same writes have to say so. If it were wrong, such a run, or one whose
// cluster went around minus, would be judged and its row would be about nothing.
//
// To be read in this order: calls.go and requests.go read the two logs, pair.go matches them,
// writes.go makes the list and what holds for every run, check.go and then row1.go to row7.go say
// what each row needs.
//
// Every time is from one clock, in microseconds. Nothing depends on the order of the lines.
package situation

import (
	"errors"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Files are the three logs of one run B, as the readers of internal/record accept them.
type Files struct {
	Log     record.Log
	Audit   []record.AuditEvent
	Cluster record.Cluster
}

// Writes pairs the calls of minus with the requests of the audit log and lists every confirmed
// write of a Pod, StatefulSet, Deployment or ConfigMap in default, for internal/cluster. A run in
// which the two logs do not tell the same story is refused and has no list.
func Writes(f Files) ([]cluster.Write, error) {
	s, err := read(f)
	if err != nil {
		return nil, err
	}
	return s.writes(), nil
}

// story is what both logs of an accepted run say.
type story struct {
	files    Files
	row      rows.ClusterRow // set by Check only
	calls    calls
	requests []*request
}

func read(f Files) (*story, error) {
	if len(f.Log.Lines) == 0 || len(f.Audit) == 0 {
		return nil, errors.New("rule: both logs have lines: the log of minus or the audit log is empty")
	}
	if a, b := f.Log.Run, f.Cluster.Run; a.ID != b.ID || a.Part != b.Part {
		return nil, fmt.Errorf("rule: the files are of one run: minus.jsonl says run %q part %q, "+
			"cluster.jsonl run %q part %q", a.ID, a.Part, b.ID, b.Part)
	}
	calls, err := readCalls(f.Log)
	if err != nil {
		return nil, err
	}
	requests, err := readRequests(f.Audit)
	if err != nil {
		return nil, err
	}
	s := &story{files: f, calls: calls, requests: requests}
	// Each check may rely on the ones before it.
	for _, check := range []func() error{s.checkCovers, s.checkLast, s.pair, s.checkRevisions, s.checkWatches, s.checkOurs} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	return s, nil
}
