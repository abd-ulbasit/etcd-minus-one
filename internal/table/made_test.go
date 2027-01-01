package table

// Sets made by code. A test starts from nine good rows and changes what it is about.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

var variants = []fired.Variant{fired.Break, fired.Twin, fired.Clean}

var (
	yes    = questions.Result{Verdict: questions.Yes}
	no     = questions.Result{Verdict: questions.No, Reason: "a list shows ghost at version 212"}
	cannot = questions.Result{Verdict: questions.CannotJudge, Reason: "a hole"}
)

var passed = storejudge.Result{Assumptions: storejudge.Passed, Linearization: storejudge.Passed,
	Watch: storejudge.Passed, Serializable: storejudge.Passed, Name: "pass"}

// made is one run of a row that is as it must be, with every answer yes.
func made(row rows.Row, variant fired.Variant, n int) agree.Facts {
	answers := []questions.Result{yes, yes, yes}
	if row.Number == 8 {
		answers = append(answers, yes)
	}
	f := agree.Facts{ID: fmt.Sprintf("r%d-%s-%d", row.Number, variant, n), Variant: variant,
		Commit: "c0ffee", Kubernetes: "v1.37.0", Change: "create", Checker: passed, Answers: answers}
	if variant == fired.Break {
		f.Checker.Name, f.Checker.Linearization = row.Name, storejudge.Failed
		f.Checker.Watch, f.Checker.Serializable = storejudge.NotRun, storejudge.NotRun
	}
	f.Outcome = fmt.Sprint(f.Checker.Name, answers)
	// No two runs change ghost in the same microsecond.
	f.ChangedAt = int64(100*row.Number + 10*slices.Index(variants, variant) + n)
	return f
}

// nineRows is nine rows in which the breaks answer yes to everything.
func nineRows() []Set {
	var sets []Set
	for _, row := range rows.All() {
		set := Set{Row: row}
		for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
			for n := 1; n <= 3; n++ {
				set.Runs = append(set.Runs, made(row, variant, n))
			}
		}
		sets = append(sets, set)
	}
	return sets
}

// answer changes one answer of one run. Run 0 to 2 are the breaks, 3 to 5 the twins, 6 to 8 the clean runs.
func answer(sets []Set, row, run, question int, result questions.Result) {
	r := &sets[row-1].Runs[run]
	r.Answers = append([]questions.Result(nil), r.Answers...)
	r.Answers[question-1] = result
	r.Outcome = fmt.Sprint(r.Checker.Name, r.Answers, r.Healed.How)
}

// breaksSay gives the same answer to one question in all three breaks of a row.
func breaksSay(sets []Set, row, question int, result questions.Result) {
	for run := range 3 {
		answer(sets, row, run, question, result)
	}
}

func healed(sets []Set, row, run int, how string, after time.Duration) {
	r := &sets[row-1].Runs[run]
	r.Healed, r.After = questions.Healed{How: how, Round: 7}, after
	r.Outcome = fmt.Sprint(r.Checker.Name, r.Answers, how)
}

func signal(kind, name string, breaks, twins, clean int) noticed.Row {
	return noticed.Row{Signal: noticed.Signal{Kind: kind, Name: name}, Breaks: breaks, Twins: twins, Clean: clean}
}

func table(t *testing.T, sets []Set, why map[int]string) string {
	t.Helper()
	text, err := markdown(sets, why)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// line is the one line of the text that starts so.
func line(t *testing.T, text, start string) string {
	t.Helper()
	var found []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, start) {
			found = append(found, l)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one line that starts %q, got %q", start, found)
	}
	return found[0]
}

// summary is the line of the row in the first table.
func summary(t *testing.T, text string, row int) string {
	t.Helper()
	return line(t, text, fmt.Sprintf("| %d ", row))
}

// section is the part of the text about the row.
func section(t *testing.T, text string, row int) string {
	t.Helper()
	_, after, found := strings.Cut(text, fmt.Sprintf("\n## Row %d: ", row))
	if !found {
		t.Fatalf("no section for row %d", row)
	}
	after, _, _ = strings.Cut(after, "\n## ")
	return after
}

func want(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("want %q in:\n%s", part, got)
		}
	}
}
