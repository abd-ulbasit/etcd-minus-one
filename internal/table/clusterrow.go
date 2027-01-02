package table

// The section of one row of the second table.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

func clusterSection(row clusterverdict.Row, alerts alertCounts) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Row %d in a cluster: %s\n\n", row.Row, promises[row.Row])
	fmt.Fprintf(&b, "Workload: %s. This row is about one kind of workload, on one node, with one kind of store "+
		"failure. It says nothing about others.\n", workloads[row.Row])
	b.WriteString(disagreeing(row))
	b.WriteString(runList(row) + stepList(row))
	if !row.Accepted {
		b.WriteString("\nA twin answered no, so what the breaks show here does not count as an effect of the broken " +
			"promise. The runs were not compared, and the row says nothing about who noticed. The reasons of " +
			"`verdict agree`:\n\n" + block(row.Refusals))
		return b.String()
	}
	b.WriteString(alertText(row, alerts) + signalText(row))
	return b.String()
}

// disagreeing names every step and question that the breaks do not answer alike, with the answers.
func disagreeing(row clusterverdict.Row) string {
	var b strings.Builder
	for _, d := range row.Disagreements {
		var each []string
		for i, run := range runsOf(row, fired.Break) {
			s := run.Steps[d.Step-1]
			of := map[int]string{1: s.Confirmed.Verdict, 5: s.Runs.Verdict, 6: s.Agrees.Verdict}
			each = append(each, fmt.Sprintf("break %d %s", i+1, of[d.Question]))
		}
		fmt.Fprintf(&b, "\nThe breaks disagree in step %d, question %d: %s.\n", d.Step, d.Question,
			strings.Join(each, ", "))
	}
	return b.String()
}

// runName is "break 2": the place of a run among those of its variant, in the order of their IDs.
func runName(row clusterverdict.Row, run clusterverdict.Run) string {
	i := slices.IndexFunc(runsOf(row, run.Variant), func(r clusterverdict.Run) bool { return r.ID == run.ID })
	return fmt.Sprintf("%s %d", run.Variant, i+1)
}

func runList(row clusterverdict.Row) string {
	var b strings.Builder
	b.WriteString("\n| Run | ID | etcd's checker |\n|---|---|---|\n")
	for _, run := range row.Runs {
		b.WriteString(cells(runName(row, run), run.ID, checker(agree.Facts{Checker: run.Checker})))
	}
	return b.String()
}

// stepList has a line for every step of every run, with what the cluster's own objects showed at
// its end.
func stepList(row clusterverdict.Row) string {
	var b strings.Builder
	b.WriteString("\n| Run | Step | 1 | 5 | 6 | Every answer right | Rollout at the end | Pods at the end | " +
		"Restarts not judged |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, run := range row.Runs {
		for _, s := range run.Steps {
			a := answers(s)
			b.WriteString(cells(runName(row, run), fmt.Sprint(s.Number), a[0], a[1], a[2], rightFrom(run, s),
				rolloutCell(row.Row, s), podsCell(s.Pods), unaskedCell(s)))
		}
	}
	return b.String()
}

// block puts lines that may hold anything into a code block.
func block(lines []string) string { return "~~~text\n" + strings.Join(lines, "\n") + "\n~~~\n" }

// listed is a heading and a block, or the heading and "none". told counts the runs that had data: what
// none of them saw may still have been there in the others.
func listed(heading string, rows []noticed.AlertRow, told noticed.PerVariant) string {
	if len(rows) == 0 && told != (noticed.PerVariant{agree.PerVariant, agree.PerVariant, agree.PerVariant}) {
		return "\n" + heading + ": none was seen, but not every run had data.\n"
	}
	if len(rows) == 0 {
		return "\n" + heading + ": none.\n"
	}
	var lines []string
	for _, r := range rows {
		lines = append(lines, r.String())
	}
	return "\n" + heading + ":\n\n" + block(lines)
}

func alertText(row clusterverdict.Row, alerts alertCounts) string {
	text := fmt.Sprintf("\nWho noticed: %s.\n", row.Alerts.Who())
	text += fmt.Sprintf("\nThat restart came %d minutes or more after the last request or outage, in each of the "+
		"nine runs of this row.\n", watchedMinutes(row))
	text += fmt.Sprintf("\nThis cluster loads %d of the %d alerts of the chart, those that read "+
		"kube-state-metrics. At most %d of them can fire in this row before that restart. An alert that is not "+
		"loaded, or cannot fire, is no witness.\n", alerts.loaded, row.AlertNames, alerts.canFire())
	text += listed("Alerts that fired before the restart of the API server", row.Alerts.Rows, row.Alerts.Answered)
	text += listed("Pending in the last reading before the restart of the API server (pending is not fired)", row.Alerts.Pending,
		row.Alerts.Answered)
	for _, r := range row.Alerts.Pending {
		if why := alerts.never[r.Name]; why != "" {
			text += "\n" + r.Name + " cannot fire in this row before that " +
				"restart, however long it is pending: " + why + ".\n"
		}
	}
	text += "\n" + strings.ToUpper(row.Alerts.AfterRestart()[:1]) + row.Alerts.AfterRestart()[1:] + ".\n"
	return text + listed("Alerts that fired after a restart", row.Alerts.After, row.Alerts.HeardAfter)
}

// signalText lists the counters and log lines, and for a counter the alerts of the whole chart that
// name it, loaded in this cluster or not.
func signalText(row clusterverdict.Row) string {
	if len(row.Signals) == 0 {
		return "\nNo counter and no log line was in more of the breaks than of the twins and than of the " +
			"clean runs.\n"
	}
	var lines []string
	for i, s := range signalRows(row) {
		lines = append(lines, s.String())
		switch named := row.Signals[i].Alerts; {
		case len(named) > 0:
			lines = append(lines, "  alerts of the chart that name it: "+strings.Join(named, ", "))
		case s.Kind == noticed.Metric:
			lines = append(lines, "  no alert of the chart names it")
		}
	}
	return "\nCounters and lines of the API server's log, before its restart, of more breaks than twins and " +
		"than clean runs:\n\n" + block(lines)
}
