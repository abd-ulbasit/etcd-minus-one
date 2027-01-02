package table

// What one step of one run, and three runs together, are told as.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

// fiveMinutes is how long a run looks after each restart, as package clusterverdict asks.
const fiveMinutes = 5 * time.Minute

func runsOf(row clusterverdict.Row, v fired.Variant) []clusterverdict.Run {
	return slices.DeleteFunc(slices.Clone(row.Runs), func(r clusterverdict.Run) bool { return r.Variant != v })
}

// stepAnswers is one step of one run in words.
func stepAnswers(s clusterverdict.Step) string {
	a := answers(s)
	return fmt.Sprintf("1 %s, 5 %s, 6 %s", a[0], a[1], a[2])
}

// stepCell is what the breaks answered in one step. Breaks that differ are shown one by one.
func stepCell(row clusterverdict.Row, step int) string {
	var each []string
	for _, run := range runsOf(row, fired.Break) {
		each = append(each, stepAnswers(run.Steps[step]))
	}
	return shared(each)
}

// twinCell is "yes to all" for a twin of which every answer is yes, and else its steps.
func twinCell(row clusterverdict.Row) string {
	var each []string
	for _, run := range runsOf(row, fired.Twin) {
		said := "yes to all"
		if slices.ContainsFunc(run.Steps, notAllYes) {
			var steps []string
			for _, s := range run.Steps {
				steps = append(steps, fmt.Sprintf("step %d: %s", s.Number, stepAnswers(s)))
			}
			said = strings.Join(steps, ", ")
		}
		each = append(each, said)
	}
	return shared(each)
}

func notAllYes(s clusterverdict.Step) bool {
	return slices.ContainsFunc(answers(s), func(a string) bool { return a != clusterverdict.Yes })
}

// firstStep is how long a run looked before the restart of the API server, from its last request or
// outage. That is what the judge counts too (package clusterverdict, checkLength).
func firstStep(run clusterverdict.Run) time.Duration {
	return time.Duration(run.Restarts[0].Start-run.LastStart) * time.Microsecond // agree refuses a run without both
}

// watchedMinutes is how long the shortest of these runs looked before the restart of the API server,
// counted from its last request or outage, in whole minutes, rounded down. The table takes the length
// from the runs: the judge only asks for a least length, and the runs take longer.
func watchedMinutes(judged ...clusterverdict.Row) int {
	var each []time.Duration
	for _, row := range judged {
		for _, run := range row.Runs {
			each = append(each, firstStep(run))
		}
	}
	return int(slices.Min(each) / time.Minute)
}

// countsFrom is when the time of a step starts: with the end of the last request or outage, and in
// steps 2 and 3 when the program that we restarted was ready again. Before the row's change a run is
// set up and waits until it is quiet, and a restart of ours takes time too. Counted from the start of
// the step, both would be told as a time in which answers were wrong, also in a clean run.
func countsFrom(run clusterverdict.Run, s clusterverdict.Step) int64 {
	if s.Number == 1 {
		return run.LastStart
	}
	return run.Restarts[s.Number-2].Ready // agree refuses a run without both restarts
}

// rightFrom is the time until every answer was right. It is below 0 when it was so before the change.
func rightFrom(run clusterverdict.Run, s clusterverdict.Step) string {
	if s.RightFrom == 0 {
		return "not to the end of the step"
	}
	after := time.Duration(s.RightFrom-countsFrom(run, s)) * time.Microsecond
	if after < 10*time.Second {
		return rightSoon
	}
	return "after " + after.Round(time.Second).String()
}

// rolloutCell is what the StatefulSet or Deployment said of itself. Rows 1 and 5 have one: there, no
// numbers say that the last get did not find it.
func rolloutCell(row int, s clusterverdict.Step) string {
	if s.Numbers == nil && (row == 1 || row == 5) {
		return "the object was not there"
	}
	if s.Numbers == nil {
		return "no rollout"
	}
	return fmt.Sprintf("updatedReplicas %d of %d wanted", s.Numbers.UpdatedReplicas, s.Numbers.Wanted)
}

// podsCell is the Pods of default in the last round of a step: what the API showed, and the node. Both
// were read: in a step that the table shows, a failed list or reading of the node in that round is a
// hole, and a round that lies partly inside a stop of ours is one too (package cluster).
func podsCell(p clusterverdict.Pods) string {
	var said []string
	for _, pod := range p.Items {
		said = append(said, pod.Name+": "+podWords(pod))
	}
	if len(said) == 0 {
		return "none seen"
	}
	return strings.Join(said, "; ")
}

func podWords(pod clusterverdict.PodAtEnd) string {
	shown := "not listed"
	if pod.Listed {
		shown = pod.Phase
		if !pod.Ready {
			shown += ", not Ready"
		}
	}
	if pod.Runs {
		return shown + ", runs on the node"
	}
	return shown + ", does not run on the node"
}

// unaskedCell lists the restarts that our own stop may have caused, which are reported, not judged.
func unaskedCell(s clusterverdict.Step) string {
	if len(s.Unasked) == 0 {
		return "none"
	}
	var said []string
	for _, u := range s.Unasked {
		said = append(said, u.Program+" "+u.What)
	}
	return strings.Join(said, "; ")
}

// signalRows are the signals of a row as package noticed prints them.
func signalRows(row clusterverdict.Row) []noticed.Row {
	var all []noticed.Row
	for _, s := range row.Signals {
		all = append(all, noticed.Row{Signal: noticed.Signal{Kind: s.Kind, Name: s.Name, Labels: s.Labels},
			Breaks: s.Runs.Breaks, Twins: s.Runs.Twins, Clean: s.Runs.Clean})
	}
	return all
}

// unlike are the names of the alerts that do not count as noticed.
func unlike(rows []noticed.AlertRow) []string {
	var names []string
	for _, r := range rows {
		if !r.Noticed() {
			names = append(names, r.Name)
		}
	}
	return names
}

// noticedCell is who noticed, in short: the alerts that fired, then the other signals that every
// break raised and no other run did. An alert that fired and does not count, or that was pending, is
// named too: without it the line would read as if nothing had been there.
func noticedCell(row clusterverdict.Row) string {
	lines, metrics := 0, []string{}
	for _, s := range signalRows(row) {
		switch {
		case !s.Noticed():
		case s.Kind == noticed.LogLine:
			lines++
		default:
			metrics = append(metrics, s.Name)
		}
	}
	said := []string{row.Alerts.Who()}
	if fired := unlike(row.Alerts.Rows); len(fired) > 0 {
		said = append(said, "fired, but not counted as noticed: "+strings.Join(fired, ", "))
	}
	if waiting := unlike(row.Alerts.Pending); len(waiting) > 0 {
		said = append(said, "pending in the last reading before the restart of the API server: "+strings.Join(waiting, ", "))
	}
	if lines > 0 {
		said = append(said, fmt.Sprintf("log lines that only every break wrote: %d", lines))
	}
	if len(metrics) > 0 {
		slices.Sort(metrics)
		said = append(said, "counters that only every break raised: "+strings.Join(slices.Compact(metrics), ", "))
	}
	return strings.Join(said, "; ")
}
