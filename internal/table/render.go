package table

// The text of docs/TABLE.md. It holds nothing but what is in the sets, so the same runs give the same
// bytes on every machine.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

// promises are those of the table in docs/PRD.md. A test holds them against it.
var promises = map[int]string{
	1: "No change is skipped",
	2: "Changes arrive in order",
	3: "Each change arrives once",
	4: "'You are up to date' is true when it is said",
	5: "A conditional write fails if the object changed first",
	6: "A confirmed write is stored",
	7: "The revision number never goes back",
	8: "A read from cleaned-up history is refused",
	9: "A read shows the latest confirmed write",
}

// reasons says, by row, why a row whose twin is slow is in the table all the same. It is written here
// by hand, in a change that is reviewed. It is empty until a real run needs it.
var reasons = map[int]string{}

// Markdown is the table.
func Markdown(sets []Set) (string, error) { return markdown(sets, reasons) }

func markdown(sets []Set, reasons map[int]string) (string, error) {
	if err := checkReasons(sets, reasons); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(head(sets))
	b.WriteString("| Row | etcd promises | etcd's checker, breaks | 1 | 2 | 3 | 4 | Healing, breaks | Twins | Who noticed |\n" +
		"|---|---|---|---|---|---|---|---|---|---|\n")
	for _, set := range sets {
		b.WriteString(summaryLine(set))
	}
	for _, set := range sets {
		b.WriteString(rowSection(set, reasons[set.Row.Number]))
	}
	return b.String(), nil
}

// checkReasons wants a reason for each slow row and for no other. A spare one is of runs that are gone.
func checkReasons(sets []Set, reasons map[int]string) error {
	var problems []error
	for _, set := range sets {
		switch n := set.Row.Number; {
		case set.slow() && reasons[n] == "":
			problems = append(problems, fmt.Errorf("row %d: a twin answered no: the table takes the row only with "+
				"a written reason", n))
		case !set.slow() && reasons[n] != "":
			problems = append(problems, fmt.Errorf("row %d: there is a reason for a slow twin, and no twin is slow", n))
		}
	}
	return errors.Join(problems...)
}

const headText = `# What a cluster does without each of nine etcd promises

You may want to predict first: [the notebook](NOTEBOOK.md). The answers start below.

` + "`make table`" + ` writes this file from the run folders. Do not edit it by hand. These are results in our runs.

- Versions: Kubernetes %s, as the metrics of each run say. The run folders do not record the version of etcd.
  The lab takes etcd from the same download as the API server%s. All runs were built from commit %s.
- Clean-ups: verdict agree accepts a run only if the API server cleaned up old history twice, between %s and %s apart.
- Restart: the API server is restarted at least %s after the change.
- Every row has three breaks, three twins (the same disturbance, without breaking the promise) and three clean runs.
  "In all 3" means that all three showed it. Where they differ, they are listed as run 1, 2 and 3 of the row's section.
- A time is from the confirmed change to the first round of reads from which on every round was right. It is what
  our client saw at its polling interval: it reads every 1s for the first 1m0s after the row's steps and after the
  restart, and every 10s in between.
- Who noticed: a counter or a line of the API server's log, and the default alerts that name the counter.
  Not everything was looked at. Each row's section says what was left out.

The questions, answered yes, no or cannot judge:

1. Does every answer include all writes that were confirmed before it was asked for?
2. When the workload is quiet, do get, list and both watches agree?
3. Did the watch opened before the break see each change in order, exactly once? It ends at the restart.
4. Row 8 only: is page two the rest of the list as at page one, or refused as expired?

## The table

`

func head(sets []Set) string {
	first := sets[0].Runs[0]
	etcd := ""
	if first.Kubernetes == "v1.37.0" {
		etcd = ", and for 1.37.0 that is etcd 3.7.0 ([measured](PRD.md#evidence))"
	}
	return fmt.Sprintf(headText, first.Kubernetes, etcd, first.Commit, agree.CleanupLow, agree.CleanupHigh, agree.Watched)
}

// cells is a line of a table. A | inside a cell would move every cell after it.
func cells(values ...string) string {
	for i, v := range values {
		values[i] = strings.ReplaceAll(v, "|", `\|`)
	}
	return "| " + strings.Join(values, " | ") + " |\n"
}

func summaryLine(s Set) string {
	var marks []string
	if s.disagrees() {
		marks = append(marks, "runs disagree")
	}
	twins := cell(s.of(fired.Twin), twinAnswers)
	if s.slow() {
		marks = append(marks, "slowness")
		twins = "slowness, not a broken promise: " + twins
	}
	number := fmt.Sprint(s.Row.Number)
	if len(marks) > 0 {
		number += " (" + strings.Join(marks, ", ") + ")"
	}
	breaks := s.of(fired.Break)
	return cells(number, promises[s.Row.Number], cell(breaks, checker), cell(breaks, question(1)),
		cell(breaks, question(2)), cell(breaks, question(3)), fourth(breaks), healingCell(breaks), twins, s.who())
}

// fourth is the cell of question 4, which only a row with pages has.
func fourth(runs []agree.Facts) string {
	if !slices.ContainsFunc(runs, func(f agree.Facts) bool { return len(f.Answers) > 3 }) {
		return "not asked"
	}
	return cell(runs, question(4))
}

func rowSection(s Set, reason string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Row %d: %s\n\n", s.Row.Number, promises[s.Row.Number])
	if s.disagrees() {
		b.WriteString("The runs of this row disagree. Each is shown, nothing is averaged.\n\n")
	}
	if s.slow() {
		fmt.Fprintf(&b, "A twin answered no: this row shows slowness, not a broken promise. It is here because: %s\n\n", reason)
	}
	b.WriteString("| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |\n|---|---|---|---|---|---|---|---|\n")
	for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		for i, run := range s.of(variant) {
			b.WriteString(cells(fmt.Sprintf("%s %d", variant, i+1), run.ID, checker(run), question(1)(run),
				question(2)(run), question(3)(run), question(4)(run), healingAndTime(run)))
		}
	}
	b.WriteString(signals(s))
	return b.String()
}

// signals lists them in a code block: a line of a log may hold anything. Above them is what was looked
// at, so that neither a list nor the lack of one claims more.
func signals(s Set) string {
	var b strings.Builder
	b.WriteString("\n" + noticed.Note(s.of(fired.Break)[0].Change) + "\n")
	if len(s.Signals) == 0 {
		b.WriteString("\nNo signal was in more of the breaks than of the twins and than of the clean runs.\n")
		return b.String()
	}
	b.WriteString("\nSignals of more breaks than twins and than clean runs:\n\n~~~text\n")
	for _, signal := range s.Signals {
		b.WriteString(signal.String() + "\n")
		switch alerts, looked := s.Alerts[signal.Name]; {
		case len(alerts) > 0:
			b.WriteString("  alerts that name it: " + strings.Join(alerts, ", ") + "\n")
		case looked:
			b.WriteString("  no default alert names it\n")
		case signal.Kind == noticed.Metric:
			b.WriteString("  alerts were not looked up\n")
		}
	}
	b.WriteString("~~~\n")
	return b.String()
}
