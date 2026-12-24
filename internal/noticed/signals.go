package noticed

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Window is the time in which a signal counts: from the start of the row's change to the start of the
// restart, in microseconds since 1970. Both ends are inside.
type Window struct {
	Change   string // what the change does: create, update or delete. The reasons name it.
	From, To int64
}

// The metrics are read every 30 seconds, and some counter changes between any two readings, if
// only the one that counts the reading itself. So a longer silence than this is a hole.
const maxSilence = 90 * time.Second

// Signals returns what one run raised in its window. log is the log of the API server as it ran
// before the restart. That server must have run with TZ=UTC: klog writes local time and no zone.
// A file that does not cover the window is an error, never an empty set.
func Signals(run string, w Window, m record.Metrics, log io.Reader) (Set, error) {
	if w.To <= w.From {
		return nil, fmt.Errorf("finding the window of run %s: the restart is not after the %s", run, w.Change)
	}
	if m.Run.ID != run {
		return nil, fmt.Errorf("the metrics are of run %s, the observation of run %s", m.Run.ID, run)
	}
	set := Set{}
	if err := addCounters(set, w, m.Lines); err != nil {
		return nil, fmt.Errorf("reading the metrics of run %s: %w", run, err)
	}
	if err := addLogLines(set, w, log); err != nil {
		return nil, fmt.Errorf("reading the API server log of run %s: %w", run, err)
	}
	return set, nil
}

// addCounters adds every counter series that is higher at the end of the window than at its start.
func addCounters(set Set, w Window, lines []record.Metric) error {
	if err := readThroughout(w, lines); err != nil {
		return err
	}
	start, end := map[Signal]float64{}, map[Signal]float64{}
	for _, line := range lines {
		if line.T > w.To || !counter(line.Name) {
			continue
		}
		value, err := strconv.ParseFloat(line.Value, 64)
		if err != nil {
			return fmt.Errorf("value of %s%s: %w", line.Name, line.Labels, err)
		}
		signal := Signal{Kind: Metric, Name: line.Name, Labels: line.Labels}
		if line.T <= w.From {
			start[signal] = value
		}
		end[signal] = value
	}
	for signal, value := range end {
		// A series with no reading before the change grew from 0.
		if value > start[signal] {
			set[signal] = true
		}
	}
	return nil
}

// readThroughout refuses metrics that do not cover the window from end to end. A counter that grew
// while nothing was read would otherwise look like one that did not grow.
func readThroughout(w Window, lines []record.Metric) error {
	var previous, newest int64 // newest is the last reading up to the restart
	before := false
	for _, line := range lines {
		if line.T < previous {
			return fmt.Errorf("times go back at %s%s", line.Name, line.Labels)
		}
		previous = line.T
		if line.T > w.To {
			continue
		}
		if before && line.T > w.From && line.T-newest > maxSilence.Microseconds() {
			return fmt.Errorf("no reading for more than %s before %s%s", maxSilence, line.Name, line.Labels)
		}
		before = before || line.T <= w.From
		newest = line.T
	}
	if !before || newest <= w.From {
		return fmt.Errorf("need a reading before the %s and one after it, before the restart", w.Change)
	}
	if w.To-newest > maxSilence.Microseconds() {
		return fmt.Errorf("no reading for more than %s before the restart", maxSilence)
	}
	return nil
}

func counter(name string) bool {
	return strings.HasSuffix(name, "_total") || strings.HasSuffix(name, "_count")
}
