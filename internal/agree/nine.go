package agree

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// What a row asks of nine runs, docs/milestones/1.md.
const (
	runsPerVariant = 3
	allRuns        = 3 * runsPerVariant
	// watched is how long a run must look between the confirmed change and the restart.
	watched = 20 * time.Minute
)

// The bounds of "about 5 minutes apart". The compactor of the API server waits the whole
// interval, 5 minutes by default, only after its last round has ended, then makes a
// transaction and the Compact call:
// https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/etcd3/compact.go
// So two calls are never much less than 5 minutes apart. minus notes the end of a call a moment
// after it has answered, so a few seconds less are allowed. A round without a Compact call
// makes the gap 10 minutes or more. 6 minutes leaves a slow machine a minute, and is far from that.
const (
	cleanupLow  = 5*time.Minute - 5*time.Second
	cleanupHigh = 6 * time.Minute
)

// Agreement is the verdict on nine folders.
type Agreement struct {
	Runs     []Run
	Refusals []string // every reason, empty when the runs agree
	Noticed  []string // who noticed, only when the runs agree
	// shown are the refusals that a table can show, see Blocking.
	shown []string
}

// ExitCode is 0 only when nothing is refused.
func (a Agreement) ExitCode() int { return exitCode(a.Refusals) }

func (a *Agreement) refuse(format string, args ...any) {
	a.Refusals = append(a.Refusals, fmt.Sprintf(format, args...))
}

// Agree is AgreeRow for row 1. The script that runs row 1 and the check of its committed runs name
// no row.
func Agree(dirs []string, rulesDir string) Agreement { return AgreeRow(rows.All()[0], dirs, rulesDir) }

// AgreeRow judges every folder again from its raw files and says whether the runs of the row agree.
// rulesDir holds the alert rules, or is "" when there is none to look in.
func AgreeRow(row rows.Row, dirs []string, rulesDir string) Agreement {
	var a Agreement
	if len(dirs) != allRuns {
		a.refuse("want exactly %d folders, got %d", allRuns, len(dirs))
	}
	for _, dir := range dirs {
		run := Judge(dir)
		for _, reason := range run.Refusals {
			a.refuse("%s: %s", dir, reason)
			if slices.Contains(run.slow, reason) {
				a.shown = append(a.shown, a.Refusals[len(a.Refusals)-1])
			}
		}
		a.checkRow(run, row)
		a.checkLength(run)
		if run.judged {
			run.signals, run.blind = signalsOf(run)
		}
		run.files.dropLines()
		a.Runs = append(a.Runs, run)
	}
	a.checkVariants()
	a.checkIDs()
	a.checkCommits()
	a.checkFormats()
	a.checkSame()
	a.whoNoticed(rulesDir)
	return a
}

// checkRow refuses a folder of another row. Rows with the same steps have runs that look alike, and
// each has to have its own.
func (a *Agreement) checkRow(run Run, row rows.Row) {
	// A folder without a row is refused already.
	if got := run.files.RowNumber; got != 0 && got != row.Number {
		a.refuse("%s: want.json says row %d, and row %d was asked for", run.Dir, got, row.Number)
	}
}

// checkFormats wants one format in every file of the set.
func (a *Agreement) checkFormats() {
	first := map[int]string{} // the format to the first file that has it
	for _, run := range a.Runs {
		for _, f := range run.files.formats {
			if first[f.format] == "" {
				first[f.format] = run.Dir + "/" + f.file
			}
		}
	}
	if len(first) > 1 {
		a.refuse("want one format in every file of every run: %s is of format 1, %s of format %d",
			first[0], first[record.Format2], record.Format2)
	}
}

// dropLines lets go of the records of a judged run. Nine long runs are too much to keep at once.
func (f *files) dropLines() {
	f.LogA, f.LogB = record.Log{}, record.Log{}
	f.Observation, f.Metrics = record.Observation{}, record.Metrics{}
}

// checkLength wants the run to be long enough for the history to be cleaned up.
func (a *Agreement) checkLength(run Run) {
	f := run.files
	restarts := restartsOf(f.Observation)
	change := f.change
	if change.Op == "" || len(restarts) != 1 {
		a.refuse("%s: cannot measure the run: it needs the change of ghost and one restart", run.Dir)
		return
	}
	restart := restarts[0].Start
	if got := time.Duration(restart-change.End) * time.Microsecond; got < watched {
		a.refuse("%s: %s between the %s and the restart, want %s or more", run.Dir, got, change.Op, watched)
	}
	// A log that was refused has no clean-ups to count, and its refusal is listed already.
	if f.flagB == nil {
		return
	}
	var between []int64
	for _, t := range f.flagB.Compactions {
		if t >= change.End && t <= restart {
			between = append(between, t)
		}
	}
	for i := 1; i < len(between); i++ {
		gap := time.Duration(between[i]-between[i-1]) * time.Microsecond
		if gap >= cleanupLow && gap <= cleanupHigh {
			return
		}
	}
	a.refuse("%s: no two history clean-ups about 5 minutes apart between the %s and the restart: "+
		"%d successful Compact calls there", run.Dir, change.Op, len(between))
}

func (a *Agreement) checkVariants() {
	count := map[fired.Variant]int{}
	for _, run := range a.Runs {
		count[run.files.Variant]++
	}
	for _, v := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		if count[v] != runsPerVariant {
			a.refuse("want %d %s runs, got %d", runsPerVariant, v, count[v])
		}
	}
}

// checkIDs also finds one folder that is given twice, under whatever name.
func (a *Agreement) checkIDs() {
	seen := map[string]string{}
	changes := map[int64]string{} // a copy under another ID still has the times of the run
	for _, run := range a.Runs {
		id := run.files.ID
		if other, twice := seen[id]; twice && id != "" {
			a.refuse("%s and %s have the same run ID %q: nine runs need nine IDs", other, run.Dir, id)
		}
		seen[id] = run.Dir
		at := run.files.change.Start
		if other, twice := changes[at]; twice && at != 0 {
			// The d makes "created", "updated" or "deleted".
			a.refuse("%s and %s %sd ghost in the same microsecond: they are one run", other, run.Dir,
				run.files.change.Op)
		}
		changes[at] = run.Dir
	}
}

// checkCommits wants one commit, known and clean, in every file of every run.
func (a *Agreement) checkCommits() {
	var all []string
	for _, run := range a.Runs {
		for _, c := range run.files.Commits {
			if c.Value == "unknown" || strings.HasSuffix(c.Value, "-modified") {
				a.refuse("%s: %s was built from commit %q: want a known commit without changes",
					run.Dir, c.File, c.Value)
			}
			if !slices.Contains(all, c.Value) {
				all = append(all, c.Value)
			}
		}
	}
	if len(all) != 1 {
		a.refuse("want one commit in every file of every run, got %q", all)
	}
}

// checkSame lists the runs of a variant that differ. They are never averaged.
func (a *Agreement) checkSame() {
	for _, v := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		var told, outcomes []string
		for _, run := range a.Runs {
			if run.files.Variant != v || !run.judged {
				continue
			}
			outcome := outcomeOf(run)
			told = append(told, run.Dir+": "+outcome)
			if !slices.Contains(outcomes, outcome) {
				outcomes = append(outcomes, outcome)
			}
		}
		if len(outcomes) > 1 {
			a.refuse("the %s runs disagree: %s", v, strings.Join(told, "; "))
			a.shown = append(a.shown, a.Refusals[len(a.Refusals)-1])
		}
	}
}

// outcomeOf is what must be the same in the runs of one variant: the name, the answers
// and how it healed. The reasons and times differ from run to run.
func outcomeOf(run Run) string {
	var verdicts []string
	for _, answer := range asked(run.answers) {
		verdicts = append(verdicts, answer.Verdict.String())
	}
	return fmt.Sprintf("name %s, answers %s, healed %q", run.etcd.Name,
		strings.Join(verdicts, "/"), run.answers.Healed.How)
}
