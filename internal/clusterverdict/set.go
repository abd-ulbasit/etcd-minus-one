package clusterverdict

// The nine folders of a row. No run and no row can be left out: a Row is Accepted only with nine
// accepted runs, three of each variant, and nothing here takes a wish for fewer. Nothing is averaged.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const allRuns = 3 * agree.PerVariant

// Agree judges every folder again from its raw files and gives the verdict on the row with this
// number. rulesDir holds the alert rules: without them no row is accepted.
func Agree(number int, dirs []string, rulesDir string) Row {
	var runs []Run
	for _, dir := range dirs {
		runs = append(runs, Judge(dir))
	}
	return combine(number, runs, rulesDir)
}

// combine is what the nine runs must show together.
func combine(number int, runs []Run, rulesDir string) Row {
	row := Row{Row: number, Runs: runs}
	if len(runs) != allRuns {
		row.refuse("rule: a row has nine folders: found %d, want %d", len(runs), allRuns)
	}
	if _, err := rows.ClusterByNumber(number); err != nil {
		row.refuse("rule: a row of a cluster is asked for: %v", err)
	}
	for _, run := range runs {
		row.checkRun(run)
	}
	row.checkVariants()
	row.checkOwnRuns()
	row.checkCommits()
	row.checkSame()
	row.Disagreements = disagreements(runs)
	row.whoNoticed(rulesDir)
	// What each run raised is compared now. It stays in the file of the run: nine times some 900
	// lines would be most of the file of the row.
	row.Runs = slices.Clone(row.Runs)
	for i := range row.Runs {
		row.Runs[i].Signals = nil
	}
	row.Accepted = len(row.Refusals) == 0
	return row
}

func (r *Row) refuse(format string, args ...any) {
	r.Refusals = append(r.Refusals, fmt.Sprintf(format, args...))
}

// checkRun asks of each of the nine what one run does not ask of itself.
func (r *Row) checkRun(run Run) {
	r.Refusals = append(r.Refusals, run.Refusals...)
	// Judge leaves no such run. Without this line one could still fill a row.
	if !run.Accepted && len(run.Refusals) == 0 {
		r.refuse("%s: rule: every run is accepted: this one is not", run.Dir)
	}
	// A folder without a row is refused already.
	if run.Row != 0 && run.Row != r.Row {
		r.refuse("%s: rule: every folder is of the row asked for: found row %d, want row %d", run.Dir, run.Row, r.Row)
	}
	r.checkLength(run)
}

// checkLength wants 20 minutes from the last start to the restart of the API server, 5 minutes after
// the end of each restart, and both restarts in that order. Then it wants clean-ups of old history.
func (r *Row) checkLength(run Run) {
	if !run.bothRestarts() {
		var found []string
		for _, restart := range run.Restarts {
			found = append(found, restart.What)
		}
		r.refuse("%s: rule: the API server and then the kubelet are restarted: found %q, want "+
			`["apiserver" "kubelet"]`, run.Dir, found)
		return
	}
	api, kubelet := run.Restarts[0], run.Restarts[1]
	for _, part := range []struct {
		what     string
		from, to int64
		want     time.Duration
	}{
		{"from the last request or outage to the restart of the API server", run.LastStart, api.Start, agree.Watched},
		{"after the restart of the API server, until that of the kubelet", api.Ready, kubelet.Start, afterRestart},
		{"after the restart of the kubelet, until the last round ends", kubelet.Ready, run.End, afterRestart},
	} {
		if got := time.Duration(part.to-part.from) * time.Microsecond; got < part.want {
			r.refuse("%s: rule: long enough %s: found %s, want %s or more", run.Dir, part.what, got, part.want)
		}
	}
	// A run that was not judged has no Compact calls to count, and is refused already.
	if len(run.Steps) == 0 {
		return
	}
	if between, found := agree.FiveMinutesApart(run.Cleanups, run.LastStart, api.Start); !found {
		r.refuse("%s: rule: history clean-ups between the last request or outage and the restart of the API "+
			"server: found %d successful Compact calls there, want two in a row from %s to %s apart", run.Dir,
			between, agree.CleanupLow, agree.CleanupHigh)
	}
}

// afterRestart is how long a run must look after each restart.
const afterRestart = 5 * time.Minute

func (r *Row) checkVariants() {
	count := map[fired.Variant]int{}
	for _, run := range r.Runs {
		count[run.Variant]++
	}
	for _, v := range variants {
		if count[v] != agree.PerVariant {
			r.refuse("rule: three runs of each variant: found %d %s runs, want %d", count[v], v, agree.PerVariant)
		}
	}
}

// checkOwnRuns also finds one folder that is given twice, under whatever name. A copy under another ID
// still has the time of its first request.
func (r *Row) checkOwnRuns() {
	ids, times := map[string]string{}, map[int64]string{}
	for _, run := range r.Runs {
		if other, twice := ids[run.ID]; twice && run.ID != "" {
			r.refuse("%s and %s: rule: nine runs have nine IDs: both have %q", other, run.Dir, run.ID)
		}
		if other, twice := times[run.FirstRequest]; twice && run.FirstRequest != 0 {
			r.refuse("%s and %s: rule: no two runs send their first request at the same time: both at %d, "+
				"so they are one run", other, run.Dir, run.FirstRequest)
		}
		ids[run.ID], times[run.FirstRequest] = run.Dir, run.Dir
	}
}

// checkCommits wants every commit known and clean.
func (r *Row) checkCommits() {
	for _, run := range r.Runs {
		for _, c := range run.Commits {
			if !agree.KnownCommit(c.Commit) {
				r.refuse("%s: rule: a known commit without changes: %s was built from %q", run.Dir, c.File, c.Commit)
			}
		}
	}
}

// oneValue wants the same value everywhere, and names each that there is, so that two of them cannot
// pass for one.
func (r *Row) oneValue(what, where string, values []string) string {
	slices.Sort(values)
	values = slices.Compact(values)
	if len(values) != 1 || values[0] == "" {
		r.refuse("rule: one %s in %s: found %q, want one", what, where, values)
	}
	return strings.Join(values, " and ")
}

// checkSame wants one commit in every file, and one version of each program in all runs.
func (r *Row) checkSame() {
	var commits, kubernetes, etcd []string
	for _, run := range r.Runs {
		for _, c := range run.Commits {
			commits = append(commits, c.Commit)
		}
		kubernetes, etcd = append(kubernetes, run.Kubernetes), append(etcd, run.Etcd)
	}
	r.Commit = r.oneValue("commit", "every file of every run", commits)
	r.Kubernetes = r.oneValue("version of Kubernetes", "all nine runs", kubernetes)
	r.Etcd = r.oneValue("version of etcd", "all nine runs", etcd)
}

// disagreements are the answers in which the breaks differ. Only the answers count: the times at
// which they were right differ from run to run.
func disagreements(runs []Run) []Disagreement {
	var differ []Disagreement
	for step := range 3 {
		verdicts := map[int][]string{}
		for _, run := range runs {
			if run.Variant != fired.Break || len(run.Steps) <= step {
				continue
			}
			for _, q := range run.Steps[step].questions() {
				verdicts[q.number] = append(verdicts[q.number], q.answer.Verdict)
			}
		}
		for _, number := range []int{1, 5, 6} {
			slices.Sort(verdicts[number])
			if len(slices.Compact(verdicts[number])) > 1 {
				differ = append(differ, Disagreement{Step: step + 1, Question: number})
			}
		}
	}
	return differ
}
