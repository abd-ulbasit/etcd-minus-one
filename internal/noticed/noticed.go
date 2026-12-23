// Package noticed lists the signals a hidden change raised: warning and error lines in the API
// server's log, counters in its metrics, and the default alerts that read such a counter. It exists
// to answer "who noticed?" for a row. If it were wrong, the table would say that nobody is told when
// somebody is, or point at a signal that healthy runs raise too.
//
// What is left out, so that no report may claim more:
//   - Gauges. They go up and down in healthy runs.
//   - A counter is known by its name ending in _total or _count. One named otherwise is not seen.
//   - Metrics are read every so often, and fall to 0 at the restart. What grew after the last
//     reading before the restart is lost.
//   - In the log only lines with a klog header count. The lines below such a line, and a panic,
//     which Go prints without a header, are not looked at.
//   - Alerts are found by searching the text of the chart. An alert that reads a recording rule,
//     which in turn reads the metric, is not found.
package noticed

import (
	"cmp"
	"fmt"
	"slices"
)

// Note says in a report what was looked at.
const Note = "Signals are counters that grew and warning or error lines of the API server's log, " +
	"between the delete and the restart. Only counters named _total or _count are looked at. " +
	"Gauges are not looked at, because they go up and down in healthy runs. What grew after the " +
	"last reading of the metrics before the restart is lost. Alerts that read a metric only " +
	"through a recording rule are not listed."

// The kinds of a signal.
const (
	LogLine = "log"
	Metric  = "metric"
)

// Signal is one thing the API server can raise.
type Signal struct {
	Kind   string
	Name   string // the metric, or the log line without time, thread and numbers
	Labels string // of a metric, as in the recording: without braces
}

// Set is the signals one run raised.
type Set map[Signal]bool

// The design compares so many runs. With fewer, "in every break and in no other run" says less.
const (
	breakRuns = 3
	otherRuns = 6
)

// Row is a signal that was more frequent in breaks than in other runs.
type Row struct {
	Signal
	Breaks int // of the 3 breaks, how many raised it
	Others int // of the 6 twin and clean runs, how many raised it
}

// Noticed says that every break raised the signal and no other run did.
func (r Row) Noticed() bool { return r.Breaks == breakRuns && r.Others == 0 }

func (r Row) String() string {
	name := r.Name
	if r.Labels != "" {
		name += "{" + r.Labels + "}"
	}
	text := fmt.Sprintf("%s %s: ", r.Kind, name)
	if r.Noticed() {
		text += "noticed: "
	}
	return text + fmt.Sprintf("%d of %d breaks, %d of %d other runs", r.Breaks, breakRuns, r.Others, otherRuns)
}

// Compare lists the signals that a larger share of the breaks raised than of the other runs.
func Compare(breaks, others []Set) ([]Row, error) {
	if len(breaks) != breakRuns || len(others) != otherRuns {
		return nil, fmt.Errorf("comparing runs: got %d breaks and %d other runs, want %d and %d",
			len(breaks), len(others), breakRuns, otherRuns)
	}
	inBreaks, inOthers := count(breaks), count(others)
	var rows []Row
	for signal, n := range inBreaks {
		// The shares n/3 and inOthers/6, compared without dividing.
		if n*otherRuns > inOthers[signal]*breakRuns {
			rows = append(rows, Row{Signal: signal, Breaks: n, Others: inOthers[signal]})
		}
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Labels, b.Labels))
	})
	return rows, nil
}

func count(runs []Set) map[Signal]int {
	n := map[Signal]int{}
	for _, run := range runs {
		for signal, raised := range run {
			if raised {
				n[signal]++
			}
		}
	}
	return n
}
