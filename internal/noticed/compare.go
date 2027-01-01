package noticed

// The comparison of the nine runs of a row of a cluster.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// PerVariant counts runs of a row, each of its three variants apart: breaks, twins, clean runs.
type PerVariant [3]int

var everyRun = PerVariant{runsPerVariant, runsPerVariant, runsPerVariant}

func (p PerVariant) total() int { return p[0] + p[1] + p[2] }

// each writes "n of m breaks, n of m twins, n of m clean runs", with said behind each part.
func (p PerVariant) each(of PerVariant, said string) string {
	return fmt.Sprintf("%d of %d breaks%s, %d of %d twins%s, %d of %d clean runs%s",
		p[0], of[0], said, p[1], of[1], said, p[2], of[2], said)
}

// AlertRow is an alert that some run saw: fired in the window or after the restart of the API
// server, or pending just before that restart.
type AlertRow struct {
	Name  string
	Later bool // it fired after the restart, where nothing is made of it
	// Pending says that it was pending at the restart, and that Runs counts the runs where it was.
	Pending bool
	// Runs counts the runs that saw it, among those that could tell, which Answered counts: those with
	// an answer, or after the restart those that had data all through.
	Runs, Answered PerVariant
	Unanswered     PerVariant // the other runs that saw it fire
}

// Noticed says that every break raised the alert in the window and no other run did. That takes an
// answer from every run.
func (r AlertRow) Noticed() bool {
	return !r.Later && !r.Pending && r.Answered == everyRun && r.Runs == PerVariant{runsPerVariant}
}

func (r AlertRow) String() string {
	text, said, others := "alert "+r.Name, "", "in a run without an answer"
	if r.Later {
		text, said, others = text+", after a restart, not counted", " with data", "in runs without data"
	}
	if r.Pending {
		text += ", pending before the restart, not counted"
	}
	text += ": "
	if r.Noticed() {
		text += "noticed: "
	}
	text += r.Runs.each(r.Answered, said)
	if !r.Later && r.Answered != everyRun {
		text += ", of those with an answer"
	}
	if u := r.Unanswered; u.total() > 0 {
		text += fmt.Sprintf(", and %s: breaks %d, twins %d, clean runs %d", others, u[0], u[1], u[2])
	}
	return text
}

// AlertReport is what a row says about alerts.
type AlertReport struct {
	Answered   PerVariant // how many runs gave an answer
	HeardAfter PerVariant // how many had data after the restart of the API server
	LaterGap   bool       // the readings of some run had a hole after the restart
	Rows       []AlertRow // every alert that fired in the window of any run
	After      []AlertRow // and after the restart
	Pending    []AlertRow // what was pending at the restart in any run
}

// Who is the answer to "which alert told somebody?". With a run that gave no answer it is never
// that none did.
func (a AlertReport) Who() string {
	if a.Answered != everyRun {
		return "no answer about alerts: " + runsOf(a.Answered, "gave one")
	}
	var names []string
	for _, row := range a.Rows {
		if row.Noticed() {
			names = append(names, row.Name)
		}
	}
	// An alert that waits longer is not in this answer. The list Pending shows which were waiting.
	text := "no alert that every break and no other run raised before the restart of the API server"
	if len(names) > 0 {
		text = "alerts before the restart of the API server: " + strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s (%d of %d runs gave an answer)", text, a.Answered.total(), runsPerVariant+otherRuns)
}

// AfterRestart says how far the list After can be taken as whole.
func (a AlertReport) AfterRestart() string {
	const unknown = "what is not listed is not known"
	if a.HeardAfter.total() == 0 {
		return "alerts after a restart: no run had data there, so " + unknown
	}
	text := "alerts after a restart: " + runsOf(a.HeardAfter, "had data there")
	if a.HeardAfter != everyRun {
		text += "; " + unknown
	}
	return text
}

func runsOf(p PerVariant, did string) string {
	return fmt.Sprintf("%d of %d runs %s (breaks %d of %d, twins %d of %d, clean runs %d of %d)", p.total(),
		runsPerVariant+otherRuns, did, p[0], runsPerVariant, p[1], runsPerVariant, p[2], runsPerVariant)
}

// Compared is who noticed in one row of a cluster.
type Compared struct {
	Signals []Row // counters and log lines, as Compare gives them
	Alerts  AlertReport
}

// CompareCluster is Compare for the runs of a cluster. A run without an answer about alerts counts
// for its counters and log lines like any other.
func CompareCluster(breaks, twins, clean []Raised) (Compared, error) {
	var sets [3][]Set
	for i, runs := range [][]Raised{breaks, twins, clean} {
		for _, run := range runs {
			sets[i] = append(sets[i], run.Signals)
		}
	}
	rows, err := Compare(sets[0], sets[1], sets[2])
	if err != nil {
		return Compared{}, err
	}
	return Compared{Signals: rows, Alerts: alertReport([3][]Raised{breaks, twins, clean})}, nil
}

func alertReport(groups [3][]Raised) AlertReport {
	var report AlertReport
	window, after, pending := map[string]*AlertRow{}, map[string]*AlertRow{}, map[string]*AlertRow{}
	// count notes that a run of variant v saw these alerts, and whether it could tell.
	count := func(rows map[string]*AlertRow, seen Set, v int, couldTell bool) {
		for s := range seen {
			if rows[s.Name] == nil {
				rows[s.Name] = &AlertRow{Name: s.Name}
			}
			if couldTell {
				rows[s.Name].Runs[v]++
			} else {
				rows[s.Name].Unanswered[v]++
			}
		}
	}
	for v, runs := range groups {
		for _, run := range runs {
			heard := run.Alerts
			if heard.Answered {
				report.Answered[v]++
			}
			// A run with a hole there had no data, as far as "nothing else fired" goes.
			whole := heard.HeardLater && !heard.LaterGap
			if whole {
				report.HeardAfter[v]++
			}
			report.LaterGap = report.LaterGap || heard.LaterGap
			count(window, heard.Fired, v, true)
			count(window, heard.Unanswered, v, false)
			count(after, heard.Later, v, whole)
			count(pending, heard.Pending, v, heard.Answered)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(window)) {
		window[name].Answered = report.Answered
		report.Rows = append(report.Rows, *window[name])
	}
	for _, name := range slices.Sorted(maps.Keys(after)) {
		after[name].Answered, after[name].Later = report.HeardAfter, true
		report.After = append(report.After, *after[name])
	}
	for _, name := range slices.Sorted(maps.Keys(pending)) {
		pending[name].Answered, pending[name].Pending = report.Answered, true
		report.Pending = append(report.Pending, *pending[name])
	}
	return report
}
