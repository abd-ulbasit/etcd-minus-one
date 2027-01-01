package table

// The table, held against text written by hand.

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// lossy is nine rows in which row 1 is the loss of the PRD.
func lossy() []Set {
	sets := nineRows()
	for run, after := range []time.Duration{1262571, 1262404, 1262600} {
		answer(sets, 1, run, 1, no)
		answer(sets, 1, run, 3, no)
		healed(sets, 1, run, questions.ByRestart, after*time.Millisecond)
		c := &sets[0].Runs[run].Checker
		c.Name, c.Linearization, c.Watch, c.Serializable = "Reliable", storejudge.Passed, storejudge.Failed, storejudge.Passed
	}
	sets[0].Signals = []noticed.Row{signal(noticed.LogLine, `E checker.go:#] "a | b"`, 3, 0, 0),
		signal(noticed.Metric, "mismatch_total", 3, 0, 0), signal(noticed.Metric, "slow_total", 2, 1, 0)}
	sets[0].Alerts = map[string][]string{"mismatch_total": {"Mismatch", "Other"}, "slow_total": nil}
	return sets
}

func TestTheFirstTable(t *testing.T) {
	t.Parallel()
	text := table(t, lossy(), nil)
	const head = `| Row | etcd promises | etcd's checker, breaks | 1 | 2 | 3 | 4 | Healing, breaks | Twins | Who noticed |
|---|---|---|---|---|---|---|---|---|---|
| 1 | No change is skipped | Reliable (not run: PrevKV) in all 3 | no in all 3 | yes in all 3 | no in all 3 | not asked | healed by the restart in all 3, after 21m2.571s, 21m2.404s, 21m2.6s | yes to all in all 3 | log: 1 line; metrics: mismatch_total; alerts: Mismatch, Other |
| 2 | Changes arrive in order | Ordered (not run: watch, serializable) in all 3 | yes in all 3 | yes in all 3 | yes in all 3 | not asked | no get or list was wrong in all 3 | yes to all in all 3 | no signal that every break and no other run raised |
`
	want(t, text, head)
	want(t, summary(t, text, 8), "| yes in all 3 | yes in all 3 | yes in all 3 | yes in all 3 |")
}

func TestOneRowRunByRun(t *testing.T) {
	t.Parallel()
	const row1 = `No change is skipped

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | r1-break-1 | Reliable (not run: PrevKV) | no | yes | no | not asked | healed by the restart, after 21m2.571s |
| break 2 | r1-break-2 | Reliable (not run: PrevKV) | no | yes | no | not asked | healed by the restart, after 21m2.404s |
| break 3 | r1-break-3 | Reliable (not run: PrevKV) | no | yes | no | not asked | healed by the restart, after 21m2.6s |
| twin 1 | r1-twin-1 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | r1-twin-2 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | r1-twin-3 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | r1-clean-1 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | r1-clean-2 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | r1-clean-3 | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the create and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

Signals of more breaks than twins and than clean runs:

~~~text
log E checker.go:#] "a | b": noticed: 3 of 3 breaks, 0 of 6 other runs
metric mismatch_total: noticed: 3 of 3 breaks, 0 of 6 other runs
  alerts that name it: Mismatch, Other
metric slow_total: 2 of 3 breaks, 1 of 6 other runs
  no default alert names it
~~~
`
	want(t, section(t, table(t, lossy(), nil), 1), row1)
}

func TestTheHeadSaysWhatAReaderNeeds(t *testing.T) {
	t.Parallel()
	text := table(t, nineRows(), nil)
	head, _, _ := strings.Cut(text, "| Row |")
	want(t, head, "You may want to predict first", "(NOTEBOOK.md)", "in our runs", "Kubernetes v1.37.0",
		"3.7.0", "commit c0ffee", "between 4m55s and 6m0s apart", "at least 20m0s", "at its polling interval")
	if strings.Index(head, "predict first") > strings.Index(head, "Kubernetes") {
		t.Error("the line for readers comes first")
	}
	// The intervals are those of the client that is run.
	s := observe.DefaultSchedule(time.Hour)
	want(t, head, "every "+s.Round.String()+" for the first "+s.Dense.String(), "every "+s.Sparse.String())
	// The version of etcd is known for one version of Kubernetes only.
	other := nineRows()
	for _, set := range other {
		for i := range set.Runs {
			set.Runs[i].Kubernetes = "v1.38.0"
		}
	}
	if head, _, _ := strings.Cut(table(t, other, nil), "| Row |"); strings.Contains(head, "3.7.0") {
		t.Error(head)
	}
}

// The promises are those of the PRD, row for row.
func TestThePromisesAreThoseOfThePRD(t *testing.T) {
	t.Parallel()
	prd, err := os.ReadFile("../../docs/PRD.md")
	if err != nil {
		t.Fatal(err)
	}
	_, nine, found := strings.Cut(string(prd), "## The nine promises")
	if !found {
		t.Fatal("the PRD has no nine promises")
	}
	got := regexp.MustCompile(`(?m)^\| (\d) \| ([^|]+) \|`).FindAllStringSubmatch(nine, 9)
	if len(got) != 9 {
		t.Fatalf("%d rows", len(got))
	}
	for i, row := range got {
		if row[1] != strconv.Itoa(i+1) || promises[i+1] != strings.ReplaceAll(row[2], `"`, "'") {
			t.Errorf("row %d: %q, the PRD says %q", i+1, promises[i+1], row[2])
		}
	}
}

func TestRunsThatDisagreeAreSaidAndShown(t *testing.T) {
	t.Parallel()
	sets := lossy()
	answer(sets, 1, 1, 3, yes)
	text := table(t, sets, nil)
	want(t, summary(t, text, 1), "| 1 (runs disagree) |", "| runs disagree: no; yes; no |")
	want(t, section(t, text, 1), "The runs of this row disagree.",
		"| break 2 | r1-break-2 | Reliable (not run: PrevKV) | no | yes | yes |")
	if strings.Contains(summary(t, text, 2), "disagree") || strings.Contains(section(t, text, 2), "disagree") {
		t.Error("row 2 agrees")
	}
}

// One twin that differs from the other two marks its row as one break would.
func TestTwinsThatDisagreeAreSaid(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	answer(sets, 2, 4, 1, no)
	text := table(t, sets, map[int]string{2: "why"})
	want(t, summary(t, text, 2), "| 2 (runs disagree, slowness) |")
	want(t, section(t, text, 2), "The runs of this row disagree.")
}

// Every cell of a break: the checker's name, each answer and the healing.
func TestNoCellMergesRunsThatDiffer(t *testing.T) {
	t.Parallel()
	for run := range 3 {
		sets := nineRows()
		answer(sets, 8, run, 4, no)
		cells := strings.Split(summary(t, table(t, sets, nil), 8), "|")
		three := []string{"yes", "yes", "yes"}
		three[run] = "no"
		if got := strings.TrimSpace(cells[7]); got != "runs disagree: "+strings.Join(three, "; ") {
			t.Errorf("run %d: %q", run, got)
		}
		sets = nineRows()
		sets[1].Runs[run].Checker.Name, sets[1].Runs[run].Outcome = "Unique", "other"
		want(t, summary(t, table(t, sets, nil), 2), "runs disagree: ", "Unique (")
		sets = nineRows()
		healed(sets, 2, run, questions.Alone, 3*time.Second)
		want(t, summary(t, table(t, sets, nil), 2), "runs disagree: ", "healed alone, after 3s",
			"no get or list was wrong")
	}
}

func TestCannotJudgeIsNeitherNoNorYes(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	breaksSay(sets, 2, 1, cannot)
	healed(sets, 2, 0, "", 0)
	text := table(t, sets, nil)
	want(t, summary(t, text, 2), "| cannot judge in all 3 | yes in all 3 |", "cannot say")
	want(t, section(t, text, 2), "| cannot judge | yes |")
	// Healing that was not found because a question is no is not "nothing was wrong".
	for question, said := range map[int]string{1: "cannot say", 2: "cannot say", 3: "no get or list was wrong"} {
		sets := nineRows()
		breaksSay(sets, 3, question, no)
		want(t, summary(t, table(t, sets, nil), 3), "| "+said+" in all 3 |")
	}
	sets = nineRows()
	for run := range 3 {
		healed(sets, 3, run, questions.Never, 0)
	}
	want(t, summary(t, table(t, sets, nil), 3), "| not healed in all 3 |")
}

// What a twin showed is never in a cell of the breaks, and the other way round.
func TestATwinIsNotShownAsABreak(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	for run := 3; run < 6; run++ {
		answer(sets, 2, run, 1, no)
	}
	text := table(t, sets, map[int]string{2: "The list waits 2 seconds."})
	cells := strings.Split(summary(t, text, 2), "|")
	if strings.TrimSpace(cells[4]) != "yes in all 3" || !strings.Contains(cells[9], "slowness, not a broken promise: "+
		"1 no, 2 yes, 3 yes in all 3") {
		t.Errorf("%q", cells)
	}
	want(t, cells[1], "2 (slowness)")
	want(t, section(t, text, 2), "slowness, not a broken promise", "The list waits 2 seconds.",
		"| twin 1 | r2-twin-1 | pass | no | yes |", "| break 1 | r2-break-1 | Ordered (not run: watch, serializable) | yes |")
	sets = nineRows()
	breaksSay(sets, 2, 1, no)
	cells = strings.Split(summary(t, table(t, sets, nil), 2), "|")
	if strings.TrimSpace(cells[9]) != "yes to all in all 3" {
		t.Errorf("%q", cells)
	}
}

// A metric that every break raised and no alert reads, and one of each kind of line.
func TestWhoNoticed(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	sets[1].Signals = []noticed.Row{signal(noticed.LogLine, "E a", 3, 0, 0), signal(noticed.LogLine, "E b", 3, 0, 0),
		signal(noticed.Metric, "a_total", 3, 0, 0)}
	sets[1].Alerts = map[string][]string{"a_total": nil}
	sets[2].Signals = []noticed.Row{signal(noticed.Metric, "b_total", 3, 0, 1)}
	// Two noticed metrics: the alerts of both are told, whichever of them has one.
	two := []noticed.Row{signal(noticed.Metric, "a_total", 3, 0, 0), signal(noticed.Metric, "b_total", 3, 0, 0)}
	sets[3].Signals, sets[3].Alerts = two, map[string][]string{"a_total": {"A"}, "b_total": nil}
	sets[4].Signals, sets[4].Alerts = two, map[string][]string{"a_total": {"Z", "A"}, "b_total": {"B", "A"}}
	// Alerts that were not looked up are not "none".
	sets[5].Signals, sets[5].Alerts = two, map[string][]string{"a_total": {"A"}}
	sets[6].Signals, sets[6].Alerts = two, map[string][]string{"b_total": {"B"}}
	text := table(t, sets, nil)
	want(t, summary(t, text, 7), "| metrics: a_total, b_total; alerts: not looked up |")
	want(t, summary(t, text, 4), "| metrics: a_total, b_total; alerts: A |")
	want(t, summary(t, text, 5), "| metrics: a_total, b_total; alerts: A, B, Z |")
	want(t, summary(t, text, 6), "| metrics: a_total, b_total; alerts: not looked up |")
	want(t, section(t, text, 6), "metric b_total: noticed: 3 of 3 breaks, 0 of 6 other runs\n  alerts were not looked up\n")
	want(t, summary(t, text, 2), "| log: 2 lines; metrics: a_total; alerts: none |")
	want(t, summary(t, text, 3), "| no signal that every break and no other run raised |")
}

// "alerts: none" and "no signal" say only as much as was looked at.
func TestWhatWasNotLookedAtIsSaid(t *testing.T) {
	t.Parallel()
	sets := lossy()
	for i := range sets[0].Runs {
		sets[0].Runs[i].Change = "delete"
	}
	text := table(t, sets, nil)
	want(t, section(t, text, 1), noticed.Note("delete"), "between the delete and the restart")
	want(t, section(t, text, 2), noticed.Note("create"), "Gauges are not looked at")
	head, _, _ := strings.Cut(text, "| Row |")
	want(t, head, "Not everything was looked at")
}

// Values with a comma of their own can still be told apart.
func TestRunsThatDisagreeCanBeToldApart(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	healed(sets, 4, 0, questions.Alone, 90*time.Second)
	healed(sets, 4, 1, questions.Alone, 2*time.Second)
	want(t, summary(t, table(t, sets, nil), 4),
		"| runs disagree: healed alone, after 1m30s; healed alone, after 2s; no get or list was wrong |")
}

// A row whose twin is slow is in the table only with a written reason, and a reason without such a
// row would stand for one that is gone.
func TestASlowTwinNeedsItsReason(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	answer(sets, 4, 5, 2, no)
	for _, c := range []struct {
		reasons map[int]string
		want    string
	}{
		{nil, "row 4: a twin answered no"},
		{map[int]string{4: "why", 6: "why"}, "row 6: there is a reason for a slow twin, and no twin is slow"},
	} {
		if text, err := markdown(sets, c.reasons); err == nil || text != "" || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.reasons, err)
		}
	}
}

func TestChecksThatDidNotRunAreSaid(t *testing.T) {
	t.Parallel()
	sets := nineRows()
	for run := range 3 {
		sets[1].Runs[run].Checker.Serializable = storejudge.TimedOut
		sets[2].Runs[run].Checker = passed
		sets[2].Runs[run].Checker.Watch = storejudge.NotRun
	}
	text := table(t, sets, nil)
	want(t, summary(t, text, 2), "Ordered (not run: watch; timed out: serializable) in all 3")
	want(t, summary(t, text, 3), "pass (not run: watch) in all 3")
}

// Until a real run needs one, no row has a written reason.
func TestTheTableOfMarkdownHasNoSpareReason(t *testing.T) {
	t.Parallel()
	got, err := Markdown(lossy())
	if err != nil || got != table(t, lossy(), nil) {
		t.Error(err)
	}
}
