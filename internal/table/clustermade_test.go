package table

// Verdicts on rows of a cluster, made by code, and the folders that stand for their runs. Every text
// in them is invented.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

const loadedRules = "../../lab/cluster/rules.yaml"

const second = 1_000_000

var (
	yesAnswer = clusterverdict.Answer{Verdict: clusterverdict.Yes}
	noAnswer  = clusterverdict.Answer{Verdict: clusterverdict.No, Reason: "invented"}
)

// madeRun is a run in which every answer is yes, and every step right two seconds after its change or
// restart was over.
func madeRun(number int, variant fired.Variant, n int) clusterverdict.Run {
	run := clusterverdict.Run{Row: number, Variant: variant, ID: fmt.Sprintf("r%d-%s-%d", number, variant, n),
		Accepted: true, FirstRequest: int64(1000*number + 10*order(variant) + n), LastStart: 70 * second,
		Restarts: []clusterverdict.Restart{{What: "apiserver", Start: 1500 * second, Ready: 1560 * second},
			{What: "kubelet", Start: 3000 * second, Ready: 3004 * second}},
		Checker: storejudge.Result{Assumptions: storejudge.Passed, Linearization: storejudge.Passed,
			Watch: storejudge.Passed, Serializable: storejudge.Passed, Name: "pass"}}
	for i := range 3 {
		from := int64(i) * 1500 * second
		step := clusterverdict.Step{Number: i + 1, From: from, Confirmed: yesAnswer, Runs: yesAnswer, Agrees: yesAnswer,
			Pods: clusterverdict.Pods{Items: []clusterverdict.PodAtEnd{{Name: "keep", Listed: true,
				Phase: "Running", Ready: true, Runs: true}}}}
		if number == 1 || number == 5 {
			step.Numbers = &record.Rollout{Wanted: 2, UpdatedReplicas: 2}
		}
		step.RightFrom = countsFrom(run, step) + 2*second
		run.Steps = append(run.Steps, step)
	}
	return run
}

// madeRow is a row that is accepted, in which nobody noticed anything.
func madeRow(number int) clusterverdict.Row {
	row := clusterverdict.Row{Row: number, Accepted: true, Commit: "c0ffee1", Kubernetes: "v1.37.0",
		Etcd: "3.7.0", AlertNames: 140, Alerts: noticed.AlertReport{Answered: noticed.PerVariant{3, 3, 3},
			HeardAfter: noticed.PerVariant{3, 3, 3}}}
	for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		for n := 1; n <= 3; n++ {
			row.Runs = append(row.Runs, madeRun(number, variant, n))
		}
	}
	return row
}

// eventful has in row 1 what a row can show, in row 4 a twin that answered no, in row 5 breaks that
// disagree and in row 7 a run without an answer about alerts.
func eventful() map[int]clusterverdict.Row {
	made := map[int]clusterverdict.Row{1: madeRow(1), 4: madeRow(4), 5: madeRow(5), 7: madeRow(7)}

	one := made[1]
	for i := range 3 {
		s := &one.Runs[i].Steps[0]
		s.Confirmed, s.RightFrom = noAnswer, 0
		s.Numbers = &record.Rollout{Wanted: 2, UpdatedReplicas: 1}
	}
	first := &one.Runs[0].Steps[1]
	first.RightFrom = one.Runs[0].Restarts[0].Ready + 75*second + second/3
	first.Unasked = []clusterverdict.Unasked{{Program: "scheduler", What: "a new attempt"}}
	first.Pods.Items = append(first.Pods.Items, clusterverdict.PodAtEnd{Name: "web-0", Runs: true},
		clusterverdict.PodAtEnd{Name: "web-1", Listed: true, Phase: "Pending"})
	one.Runs[0].Checker.Name, one.Runs[0].Checker.Linearization = "Invented", storejudge.NotRun
	one.Signals = []clusterverdict.SignalCount{
		{Signal: clusterverdict.Signal{Kind: noticed.LogLine, Name: "W x.go:#] invented | line"},
			Runs: clusterverdict.Counts{Breaks: 3}, Noticed: true},
		{Signal: clusterverdict.Signal{Kind: noticed.Metric, Name: "made_total", Labels: `a="b"`},
			Runs: clusterverdict.Counts{Breaks: 3}, Noticed: true, Alerts: []string{"MadeAlert"}},
		{Signal: clusterverdict.Signal{Kind: noticed.Metric, Name: "other_total"},
			Runs: clusterverdict.Counts{Breaks: 2, Twins: 1}}}
	all := noticed.PerVariant{3, 3, 3}
	one.Alerts.Rows = []noticed.AlertRow{{Name: "MadeFired", Runs: noticed.PerVariant{3, 0, 0}, Answered: all}}
	one.Alerts.Pending = []noticed.AlertRow{{Name: "MadeWaiting", Pending: true,
		Runs: noticed.PerVariant{1, 0, 0}, Answered: all}}
	one.Alerts.After = []noticed.AlertRow{{Name: "MadeLate", Later: true,
		Runs: noticed.PerVariant{2, 0, 0}, Answered: all}}
	made[1] = one

	four := made[4]
	twin := &four.Runs[4]
	twin.Steps[1].Agrees = noAnswer
	twin.Accepted, twin.Refusals = false, []string{"run4: b: invented reason of a twin"}
	four.Accepted, four.Refusals = false, twin.Refusals
	four.Alerts = noticed.AlertReport{}
	made[4] = four

	five := made[5]
	five.Runs[1].Steps[2].Runs = noAnswer
	five.Disagreements = []clusterverdict.Disagreement{{Step: 3, Question: 5}}
	made[5] = five

	seven := made[7]
	seven.Alerts.Answered = noticed.PerVariant{3, 2, 3}
	seven.Alerts.HeardAfter = noticed.PerVariant{3, 3, 2}
	made[7] = seven
	return made
}

// runDirs makes a folder for every run of the rows, with the want.json that puts it to its row.
func runDirs(t *testing.T, made map[int]clusterverdict.Row) []string {
	t.Helper()
	var dirs []string
	for _, row := range rows.Cluster() {
		for _, run := range made[row.Number].Runs {
			dirs = append(dirs, wantFolder(t, fmt.Sprintf(`{"row": %d, "variant": %q, "run": %q, "cluster": true}`,
				row.Number, run.Variant, run.ID)))
		}
	}
	return dirs
}

func wantFolder(t *testing.T, want string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "want.json"), []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// tableOf is the table of these verdicts, as if the folders had been judged so.
func tableOf(t *testing.T, made map[int]clusterverdict.Row) (string, error) {
	t.Helper()
	return clusterTable(runDirs(t, made), loadedRules, func(n int, _ []string) clusterverdict.Row {
		row := made[n]
		// The judge gives the runs in the order of the folders, which is no order of the table.
		row.Runs = append(row.Runs[5:len(row.Runs):len(row.Runs)], row.Runs[:5]...)
		return row
	})
}
