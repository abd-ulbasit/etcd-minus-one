package noticed

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// window is the time in which a signal counts: from the start of the delete to the start of the
// restart, in microseconds since 1970. Both ends are inside.
type window struct{ from, to int64 }

// Signals returns what one run raised in its window. log is the log of the API server as it ran
// before the restart. That server must have run with TZ=UTC: klog writes local time and no zone.
// A file that does not cover the window is an error, never an empty set.
func Signals(o record.Observation, m record.Metrics, log io.Reader) (Set, error) {
	w, err := windowOf(o)
	if err != nil {
		return nil, fmt.Errorf("finding the window of run %s: %w", o.Run.ID, err)
	}
	if m.Run.ID != o.Run.ID {
		return nil, fmt.Errorf("the metrics are of run %s, the observation of run %s", m.Run.ID, o.Run.ID)
	}
	set := Set{}
	if err := addCounters(set, w, m.Lines); err != nil {
		return nil, fmt.Errorf("reading the metrics of run %s: %w", o.Run.ID, err)
	}
	if err := addLogLines(set, w, log); err != nil {
		return nil, fmt.Errorf("reading the API server log of run %s: %w", o.Run.ID, err)
	}
	return set, nil
}

// windowOf wants exactly one delete and one restart. With more, the window would be a guess.
func windowOf(o record.Observation) (window, error) {
	var deletes []record.Write
	var restarts []record.Restart
	for _, line := range o.Lines {
		switch line := line.(type) {
		case record.Write:
			if line.Op == record.OpDelete {
				deletes = append(deletes, line)
			}
		case record.Restart:
			restarts = append(restarts, line)
		}
	}
	switch {
	case len(deletes) != 1 || len(restarts) != 1:
		return window{}, fmt.Errorf("%d deletes and %d restarts, want one of each", len(deletes), len(restarts))
	case !deletes[0].OK:
		return window{}, fmt.Errorf("the delete failed: %s", deletes[0].Error)
	case restarts[0].Start <= deletes[0].Start:
		return window{}, fmt.Errorf("the restart is not after the delete")
	}
	return window{deletes[0].Start, restarts[0].Start}, nil
}

// addCounters adds every counter series that is higher at the end of the window than at its start.
func addCounters(set Set, w window, lines []record.Metric) error {
	start, end := map[Signal]float64{}, map[Signal]float64{}
	var last int64
	var before, inside bool
	for _, line := range lines {
		if line.T < last {
			return fmt.Errorf("times go back at %s%s", line.Name, line.Labels)
		}
		last = line.T
		before = before || line.T <= w.from
		inside = inside || (line.T > w.from && line.T <= w.to)
		if line.T > w.to || !counter(line.Name) {
			continue
		}
		value, err := strconv.ParseFloat(line.Value, 64)
		if err != nil {
			return fmt.Errorf("value of %s%s: %w", line.Name, line.Labels, err)
		}
		signal := Signal{Kind: Metric, Name: line.Name, Labels: line.Labels}
		if line.T <= w.from {
			start[signal] = value
		}
		end[signal] = value
	}
	// Only changes are written, but some counter changes between any two readings.
	if !before || !inside {
		return fmt.Errorf("need a reading before the delete and one after the delete, before the restart")
	}
	for signal, value := range end {
		// A series with no reading before the delete grew from 0.
		if value > start[signal] {
			set[signal] = true
		}
	}
	return nil
}

func counter(name string) bool {
	return strings.HasSuffix(name, "_total") || strings.HasSuffix(name, "_count")
}
