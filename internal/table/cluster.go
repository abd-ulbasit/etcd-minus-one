package table

// The second table: rows 1, 4, 5 and 7 in a whole cluster. Every folder is judged again from its raw
// files by package clusterverdict, and what is told is the verdict that "verdict agree -o" writes.
//
// A row that agree refuses because a twin answered no is in the table, with the reasons: that answer
// is a result (docs/milestones/3-runs.md). A row that is refused for anything else stops the table.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// clusterJudge gives the verdict on the folders of one row of a cluster. It is clusterverdict.Agree,
// except in a test, which can not make the folders of a whole cluster.
type clusterJudge func(number int, dirs []string) clusterverdict.Row

// Cluster judges the 36 run folders and gives the second table, or every reason why there is none.
// rulesDir is the pinned chart, loadedRules the file of the rules that a cluster loads. The errors
// tell no answer: they may end up in the log of a public job.
func Cluster(dirs []string, rulesDir, loadedRules string) (string, error) {
	return clusterTable(dirs, loadedRules, func(number int, dirs []string) clusterverdict.Row {
		return clusterverdict.Agree(number, dirs, rulesDir)
	})
}

func clusterTable(dirs []string, loadedRules string, judgeRow clusterJudge) (string, error) {
	var numbers []int
	for _, row := range rows.Cluster() {
		numbers = append(numbers, row.Number)
	}
	counts, err := countCanFire(loadedRules, numbers)
	if err != nil {
		return "", err
	}
	judged, err := clusterRows(dirs, numbers, judgeRow)
	if err != nil {
		return "", err
	}
	if err := againstTheRuns(judged, counts); err != nil {
		return "", err
	}
	return clusterMarkdown(judged, counts), nil
}

func clusterRows(dirs []string, numbers []int, judgeRow clusterJudge) ([]clusterverdict.Row, error) {
	byRow := map[int][]string{}
	var problems []error
	for _, dir := range slices.Sorted(slices.Values(dirs)) {
		number := runfolder.RowOf(dir, numbers)
		if number == 0 || !runfolder.IsCluster(dir) {
			problems = append(problems, fmt.Errorf("%s: want.json names no row of a cluster",
				strings.TrimSuffix(dir, "/")))
			continue
		}
		byRow[number] = append(byRow[number], dir)
	}
	var judged []clusterverdict.Row
	for _, n := range numbers {
		if len(byRow[n]) != runsPerRow {
			problems = append(problems, fmt.Errorf("row %d has %d runs, want %d", n, len(byRow[n]), runsPerRow))
			continue
		}
		row := judgeRow(n, byRow[n])
		if !row.Accepted && !refusedForTwinsOnly(row) {
			problems = append(problems, fmt.Errorf("row %d: verdict agree refuses these runs for more than a twin "+
				"that answered no, %d reasons: verdict agree -o FILE -rules DIR %d FOLDER... tells them",
				n, len(row.Refusals), n))
		}
		sortRuns(row.Runs)
		judged = append(judged, row)
	}
	// Only now: a row that was refused may hold runs that say nothing.
	if len(problems) == 0 {
		problems = append(problems, acrossRows(judged)...)
	}
	return judged, errors.Join(problems...)
}

// refusedForTwinsOnly says that every reason of the row is a no of a twin: one reason for each no,
// and no run without an answer. It counts and compares, and reads no words of the reasons.
func refusedForTwinsOnly(row clusterverdict.Row) bool {
	var explained []string
	for _, run := range row.Runs {
		if run.Variant != fired.Twin || run.Accepted {
			continue
		}
		noes, unknown := 0, len(run.Steps) != 3
		for _, step := range run.Steps {
			for _, a := range answers(step) {
				switch a {
				case clusterverdict.No:
					noes++
				case clusterverdict.Yes:
				default:
					unknown = true
				}
			}
		}
		if unknown || noes != len(run.Refusals) {
			return false
		}
		explained = append(explained, run.Refusals...)
	}
	return len(explained) > 0 && slices.Equal(slices.Sorted(slices.Values(explained)),
		slices.Sorted(slices.Values(row.Refusals)))
}

// answers are those of one step to questions 1, 5 and 6.
func answers(s clusterverdict.Step) []string {
	return []string{s.Confirmed.Verdict, s.Runs.Verdict, s.Agrees.Verdict}
}

func sortRuns(runs []clusterverdict.Run) {
	slices.SortFunc(runs, func(a, b clusterverdict.Run) int {
		return cmp.Or(cmp.Compare(order(a.Variant), order(b.Variant)), cmp.Compare(a.ID, b.ID))
	})
}

// acrossRows is what agree can not see, because it sees one row: one commit and one version of each
// program in all rows, and no run that stands for two of them.
func acrossRows(judged []clusterverdict.Row) []error {
	var problems []error
	ids, times := map[string]int{}, map[int64]int{}
	for _, row := range judged {
		first := judged[0]
		if row.Commit != first.Commit || row.Kubernetes != first.Kubernetes || row.Etcd != first.Etcd {
			problems = append(problems, fmt.Errorf("rows %d and %d: want one commit, one version of Kubernetes "+
				"and one of etcd in all rows", first.Row, row.Row))
		}
		for _, run := range row.Runs {
			if other, twice := ids[run.ID]; twice && other != row.Row {
				problems = append(problems, fmt.Errorf("rows %d and %d both have a run with ID %q", other, row.Row,
					run.ID))
			}
			if other, twice := times[run.FirstRequest]; twice && other != row.Row {
				problems = append(problems, fmt.Errorf("rows %d and %d each have a run with the same first request: "+
					"they are one run", other, row.Row))
			}
			ids[run.ID], times[run.FirstRequest] = row.Row, row.Row
		}
	}
	return problems
}
