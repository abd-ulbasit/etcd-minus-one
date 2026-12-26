package agree

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// Run is the verdict on one folder.
type Run struct {
	Dir      string
	Refusals []string // empty when the run is what its variant must be

	files   *files
	signals noticed.Set // who noticed, set by Agree
	blind   error       // why the signals could not be read
	// slow are the refusals that are a twin answering no.
	slow       []string
	kubernetes string
	judged     bool // the fields below are only set when it is true
	etcd       storejudge.Result
	answers    questions.Report
	timeline   []string
	// healedAfter is the time from the confirmed change to the round from which all are right.
	healedAfter time.Duration
}

// Judge judges one run folder from its raw files.
func Judge(dir string) Run {
	f := readFolder(dir)
	f.checkFormat()
	f.didTheFlagWork()
	f.checkRunB()
	return f.verdicts()
}

// verdicts judges a folder that was read and checked. It is apart from Judge so that a test can
// give it another row than the one package fired was asked about.
func (f *files) verdicts() Run {
	run := Run{Dir: f.Dir, files: f}
	// A run with any of these problems is never judged: an answer about it would mean nothing.
	if len(f.Problems) > 0 {
		run.Refusals = f.Problems
		return run
	}
	run.judged = true
	run.etcd, run.answers = f.Saved, f.questions()
	run.healedAfter = sinceChange(f.change, roundStart(f.Observation, run.answers.Healed.Round))
	run.timeline = timeline(f, *f.flagB, run.answers.Healed)
	run.kubernetes = kubernetesOf(f.Metrics)
	run.Refusals, run.slow = mustBe(f, run.etcd, run.answers)
	return run
}

// ExitCode is 0 only for a run that is what its variant must be.
func (r Run) ExitCode() int { return exitCode(r.Refusals) }

// checkFormat wants format 2 in every file of rows 2 to 9: only it has the marks and the second client.
func (f *files) checkFormat() {
	if f.row.Number <= 1 {
		return
	}
	for _, file := range f.formats {
		if file.format != record.Format2 {
			f.Fail("%s: a run of row %d is in format 2, this file is not", file.file, f.row.Number)
		}
	}
}

// didTheFlagWork asks package fired about both logs of minus. Of run A only the refusal counts.
func (f *files) didTheFlagWork() {
	// Without these, the reason is already in problems and there is nothing to ask.
	if f.row.Number == 0 || f.Variant == "" {
		return
	}
	if f.LogA.Run.ID != "" {
		if _, err := fired.CheckRow(f.LogA, f.row, f.Variant); err != nil {
			f.Fail("a/minus.jsonl: the flag: %v", err)
		}
	}
	if f.LogB.Run.ID == "" {
		return
	}
	report, err := fired.CheckRow(f.LogB, f.row, f.Variant)
	if err != nil {
		f.Fail("b/minus.jsonl: the flag: %v", err)
		return
	}
	f.flagB = &report
}

func (f *files) checkRunB() {
	// Without these, the reason is already in problems and there is nothing to look for.
	if f.Observation.Run.ID == "" || f.row.Number == 0 || f.Variant == "" {
		return
	}
	f.checkOutages()
	change, err := questions.Change(f.Observation, f.row)
	if err != nil {
		f.Fail("b/observation.jsonl: %v", err)
		return
	}
	f.change = change
	if deletedKeep(f.Observation) {
		f.Fail("b/observation.jsonl: keep was deleted, which no row does")
	}
	if reason := wrongBefore(f.Observation, change); reason != "" {
		f.Fail("b/observation.jsonl: %s", reason)
	}
	f.checkSameChange()
	f.checkRestartLogs()
	met := rowRules[f.row.Number].met
	if f.Variant == fired.Break {
		met = rowRules[f.row.Number].metInBreak
	}
	if f.Variant == fired.Clean || met == nil {
		return
	}
	if err := met(f.Observation, change, f.row.Late); err != nil {
		f.Fail("b/observation.jsonl: %v", err)
	}
}

// checkOutages wants the stops of etcd that the row has in this variant. A clean run has none.
func (f *files) checkOutages() {
	want := map[fired.Variant][]string{fired.Break: f.row.BreakOutages, fired.Twin: f.row.TwinOutages}[f.Variant]
	var got []string
	for _, o := range f.Observation.Outages() {
		got = append(got, o.What)
	}
	if !slices.Equal(got, want) {
		f.Fail("b/observation.jsonl: a %s run of row %d stops etcd like this: %q, the file has %q",
			f.Variant, f.row.Number, want, got)
	}
}

// questions asks them about run B, as a run of the folder's row.
func (f *files) questions() questions.Report {
	return questions.JudgeRow(f.Observation, f.row)
}

// mustBe holds the verdicts against what the variant has to show. A break of row 1 also has to answer
// one question no. In rows 2 to 9 the answers of a break are what the run is for: whatever they are,
// they are no reason to refuse it. Only a question that could not be judged is. slow are those of the
// refusals that are a twin answering no.
func mustBe(f *files, etcd storejudge.Result, answers questions.Report) (refusals, slow []string) {
	name := "pass"
	if f.Variant == fired.Break {
		name = f.row.Name
	}
	if err := storejudge.Expect(etcd, name); err != nil {
		refusals = append(refusals, fmt.Sprintf("a %s wants %q from etcd's checker, which gave: %s",
			f.Variant, name, strings.Join(strings.Fields(etcd.String()), " ")))
	}
	all := asked(answers)
	times := map[int]string{3: "three", 4: "four"}[len(all)]
	for i, answer := range all {
		switch {
		case f.Variant != fired.Break && answer.Verdict != questions.Yes:
			refusals = append(refusals, fmt.Sprintf("a %s wants %s times yes: question %d is %s: %s",
				f.Variant, times, i+1, answer.Verdict, answer.Reason))
			if f.Variant == fired.Twin && answer.Verdict == questions.No {
				slow = append(slow, refusals[len(refusals)-1])
			}
		case f.Variant == fired.Break && answer.Verdict == questions.CannotJudge:
			refusals = append(refusals, fmt.Sprintf("a break wants every question judged: question %d is %s: %s",
				i+1, answer.Verdict, answer.Reason))
		}
	}
	isNo := func(r questions.Result) bool { return r.Verdict == questions.No }
	if f.row.Number == 1 && f.Variant == fired.Break && !slices.ContainsFunc(all, isNo) {
		refusals = append(refusals, "a break wants at least one question answered no")
	}
	return refusals, slow
}

// asked is the answers the row has, in the order of the questions they answer here: the three of every
// row, and in a row with pages question 4.
func asked(answers questions.Report) []questions.Result {
	all := []questions.Result{answers.Confirmed, answers.Agreement, answers.InOrder}
	if answers.Pages != nil {
		all = append(all, *answers.Pages)
	}
	return all
}
