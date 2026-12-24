package agree

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// Run is the verdict on one folder.
type Run struct {
	Dir      string
	Refusals []string // empty when the run is what its variant must be

	files    *files
	signals  noticed.Set // who noticed, set by Agree
	blind    error       // why the signals could not be read
	judged   bool        // the fields below are only set when it is true
	etcd     storejudge.Result
	answers  questions.Report
	timeline []string
	// healedAfter is the time from the confirmed delete to the round from which all are right.
	healedAfter time.Duration
}

// Judge judges one run folder from its raw files.
func Judge(dir string) Run {
	f := readFolder(dir)
	run := Run{Dir: dir, files: f}
	f.didTheFlagWork()
	f.checkRunB()
	// A run with any of these problems is never judged: an answer about it would mean nothing.
	if len(f.Problems) > 0 {
		run.Refusals = f.Problems
		return run
	}
	run.judged = true
	run.etcd, run.answers = f.Saved, questions.Judge(f.Observation)
	deleted, _ := ghostDelete(f.Observation)
	run.healedAfter = sinceDelete(deleted, roundStart(f.Observation, run.answers.Healed.Round))
	run.timeline = timeline(f, *f.flagB, run.answers.Healed)
	run.Refusals = mustBe(f, run.etcd, run.answers)
	return run
}

// ExitCode is 0 only for a run that is what its variant must be.
func (r Run) ExitCode() int { return exitCode(r.Refusals) }

// didTheFlagWork asks package fired about both logs of minus. Of run A only the refusal counts.
func (f *files) didTheFlagWork() {
	// Without these, the reason is already in problems and there is nothing to ask.
	if f.row.Number == 0 || f.Variant == "" {
		return
	}
	if f.LogA.Run.ID != "" {
		if _, err := fired.Check(f.LogA, f.row.want(f.Variant)); err != nil {
			f.Fail("a/minus.jsonl: the flag: %v", err)
		}
	}
	if f.LogB.Run.ID == "" {
		return
	}
	report, err := fired.Check(f.LogB, f.row.want(f.Variant))
	if err != nil {
		f.Fail("b/minus.jsonl: the flag: %v", err)
		return
	}
	f.flagB = &report
}

func (f *files) checkRunB() {
	if f.Observation.Run.ID == "" {
		return
	}
	deleted, ok := ghostDelete(f.Observation)
	if !ok {
		f.Fail("b/observation.jsonl: ghost was never deleted")
		return
	}
	f.deletedAt = deleted.Start
	if reason := wrongBefore(f.Observation, deleted); reason != "" {
		f.Fail("b/observation.jsonl: %s", reason)
	}
	f.checkSameDelete(deleted)
	f.checkRestartLogs(deleted)
	if f.Variant == fired.Twin {
		if err := listedWhileLate(f.Observation, deleted); err != nil {
			f.Fail("b/observation.jsonl: %v", err)
		}
	}
}

// mustBe holds the verdicts against what the variant has to show.
func mustBe(f *files, etcd storejudge.Result, answers questions.Report) []string {
	var refusals []string
	name := "pass"
	if f.Variant == fired.Break {
		name = f.row.Broken
	}
	if err := storejudge.Expect(etcd, name); err != nil {
		refusals = append(refusals, fmt.Sprintf("a %s wants %q from etcd's checker, which gave: %s",
			f.Variant, name, strings.Join(strings.Fields(etcd.String()), " ")))
	}
	three := []questions.Result{answers.Confirmed, answers.Agreement, answers.InOrder}
	for i, answer := range three {
		switch {
		case f.Variant != fired.Break && answer.Verdict != questions.Yes:
			refusals = append(refusals, fmt.Sprintf("a %s wants three times yes: question %d is %s: %s",
				f.Variant, i+1, answer.Verdict, answer.Reason))
		case f.Variant == fired.Break && answer.Verdict == questions.CannotJudge:
			refusals = append(refusals, fmt.Sprintf("a break wants every question judged: question %d is %s: %s",
				i+1, answer.Verdict, answer.Reason))
		}
	}
	isNo := func(r questions.Result) bool { return r.Verdict == questions.No }
	if f.Variant == fired.Break && !slices.ContainsFunc(three, isNo) {
		refusals = append(refusals, "a break wants at least one question answered no")
	}
	return refusals
}
