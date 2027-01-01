package noticed

// What one run in a whole cluster raised: its counters and log lines, as on one API server, and the
// alerts that fired.

import (
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The Pod that is there before every row and is never touched. Its create is not part of the row.
const keepPod = "keep"

// ClusterNote says in a report what was looked at in a run of a cluster.
func ClusterNote() string {
	return "Signals are counters of the API server that grew, warning or error lines of its log, and " +
		"alerts that fired, between the first request of the row and the restart of the API server. " +
		"Pending is not fired. Every alert that fired is listed. Apart and not counted are those that fired " +
		"after a restart, and those pending at the restart: some wait longer than the time looked at. That " +
		"restart is at least 20 minutes after the last request. A run with a gap in the data of Prometheus, " +
		"or without our own rule firing, gives no answer about alerts. Gauges are not looked at, and only " +
		"counters named _total or _count are. An alert that reads a metric of the API " +
		"server only through a recording rule is not listed as naming it."
}

// Raised is what one run in a cluster raised.
type Raised struct {
	Signals Set // counters and log lines
	Alerts  Heard
}

// ClusterSignals is Signals for a run in a cluster: the window comes from cluster.jsonl, and the
// alerts are heard too. log is the log of the API server as it ran before the restart. A file of
// another run is an error. A gap in the alerts is not one: it is in Raised.
func ClusterSignals(run string, c record.Cluster, m record.Metrics, log io.Reader, a record.Alerts) (Raised, error) {
	if c.Run.ID != run {
		return Raised{}, fmt.Errorf("cluster.jsonl is of run %s, not of run %s", c.Run.ID, run)
	}
	if a.Run.ID != run {
		return Raised{}, fmt.Errorf("alerts.jsonl is of run %s, not of run %s", a.Run.ID, run)
	}
	w, err := clusterWindow(c)
	if err != nil {
		return Raised{}, fmt.Errorf("finding the window of run %s: %w", run, err)
	}
	set, err := Signals(run, w, m, log)
	if err != nil {
		return Raised{}, err
	}
	return Raised{Signals: set, Alerts: hear(w, lastRound(c), a.Lines)}, nil
}

// lastRound is when the client's last round ended: it makes rounds until the run is over. It gives 0
// for a file without a round.
func lastRound(c record.Cluster) int64 {
	var end int64
	for _, line := range c.Lines {
		if r, ok := line.(record.Round); ok {
			end = max(end, r.End)
		}
	}
	return end
}

// clusterWindow goes from the first request of the row to the restart of the API server.
func clusterWindow(c record.Cluster) (Window, error) {
	w := Window{Change: "first request"}
	var starts []int64 // of the requests of the row
	restarts := 0
	for _, line := range c.Lines {
		switch l := line.(type) {
		case record.Request:
			setUp := l.Op == record.OpCreate && l.Resource == record.ResourcePods && l.Name == keepPod
			if !setUp {
				starts = append(starts, l.Start)
			}
		case record.Step:
			if l.What == record.StepAPIServer {
				restarts++
				w.To = l.Start
			}
		}
	}
	switch {
	case len(starts) == 0:
		return w, errors.New("cluster.jsonl has no request of the row")
	case restarts != 1:
		return w, fmt.Errorf("cluster.jsonl has %d restarts of the API server, want 1", restarts)
	}
	w.From = slices.Min(starts)
	return w, nil
}
