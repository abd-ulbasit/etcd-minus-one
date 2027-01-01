// Package noticed lists the signals a hidden change raised: warning and error lines in the API
// server's log, counters in its metrics, and the default alerts that read such a counter. In a whole
// cluster it also counts the alerts that fired. It exists to answer "who noticed?" for a row. If it
// were wrong, the table would say that nobody is told when somebody is, or when nothing was measured,
// or point at a signal that healthy runs raise too.
//
// What is left out, so that no report may claim more:
//   - A signal that the twins, or the clean runs, raise in as many runs as the breaks, or in more. It
//     is not listed, although the other of the two groups may never raise it.
//   - Gauges. They go up and down in healthy runs.
//   - A counter is known by its name ending in _total or _count. One named otherwise is not seen.
//   - Metrics are read every so often, and fall to 0 at the restart. What grew after the last
//     reading before the restart is lost.
//   - In the log only lines with a klog header count. The lines below such a line, and a panic,
//     which Go prints without a header, are not looked at.
//   - Of the alerts that fired, only those of the loaded rules can be seen.
//   - Alerts that name a metric are found by searching the text of the chart. An alert that reads
//     a recording rule, which in turn reads the metric, is not found.
package noticed

import (
	"cmp"
	"fmt"
	"slices"
)

// Note says in a report what was looked at. change is what the row's change does.
func Note(change string) string {
	return "Signals are counters that grew and warning or error lines of the API server's log, " +
		"between the " + change + " and the restart. Only counters named _total or _count are looked at. " +
		"Gauges are not looked at, because they go up and down in healthy runs. What grew after the " +
		"last reading of the metrics before the restart is lost. Alerts that read a metric only " +
		"through a recording rule are not listed."
}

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

// The design compares three runs of each variant. With fewer, "in every break and in no other run"
// says less.
const (
	runsPerVariant = 3
	otherRuns      = 2 * runsPerVariant // the twins and the clean runs
)

// Row is a signal that was more frequent in the breaks than in the twins and than in the clean runs.
type Row struct {
	Signal
	Breaks       int // of the 3 breaks, how many raised it
	Twins, Clean int // the same of the 3 twins and of the 3 clean runs
}

// Noticed says that every break raised the signal and no other run did.
func (r Row) Noticed() bool { return r.Breaks == runsPerVariant && r.Twins+r.Clean == 0 }

func (r Row) String() string {
	name := r.Name
	if r.Labels != "" {
		name += "{" + r.Labels + "}"
	}
	text := fmt.Sprintf("%s %s: ", r.Kind, name)
	if r.Noticed() {
		text += "noticed: "
	}
	return text + fmt.Sprintf("%d of %d breaks, %d of %d other runs",
		r.Breaks, runsPerVariant, r.Twins+r.Clean, otherRuns)
}

// Compare lists the signals that more of the breaks raised than of the twins, and more than of the
// clean runs. Twins and clean runs are not one group: in row 7 a clean run has no outage, so what the
// outage raises in every twin would look like a signal of the break.
func Compare(breaks, twins, clean []Set) ([]Row, error) {
	if len(breaks) != runsPerVariant || len(twins) != runsPerVariant || len(clean) != runsPerVariant {
		return nil, fmt.Errorf("comparing runs: got %d breaks, %d twins and %d clean runs, want %d of each",
			len(breaks), len(twins), len(clean), runsPerVariant)
	}
	inBreaks, inTwins, inClean := count(breaks), count(twins), count(clean)
	var rows []Row
	for signal, n := range inBreaks {
		if n > inTwins[signal] && n > inClean[signal] {
			rows = append(rows, Row{Signal: signal, Breaks: n, Twins: inTwins[signal], Clean: inClean[signal]})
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
