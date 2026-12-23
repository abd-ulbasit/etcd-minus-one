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
	if len(f.problems) > 0 {
		run.Refusals = f.problems
		return run
	}
	run.judged = true
	run.etcd, run.answers = f.saved, questions.Judge(f.observation)
	deleted, _ := ghostDelete(f.observation)
	run.healedAfter = sinceDelete(deleted, roundStart(f.observation, run.answers.Healed.Round))
	run.timeline = timeline(f, *f.flagB, run.answers.Healed)
	run.Refusals = mustBe(f, run.etcd, run.answers)
	return run
}

// ExitCode is 0 only for a run that is what its variant must be.
func (r Run) ExitCode() int { return exitCode(r.Refusals) }

// didTheFlagWork asks package fired about both logs of minus. Of run A only the refusal counts.
func (f *files) didTheFlagWork() {
	// Without these, the reason is already in problems and there is nothing to ask.
	if f.row.Number == 0 || f.variant == "" {
		return
	}
	if f.logA.Run.ID != "" {
		if _, err := fired.Check(f.logA, f.row.want(f.variant)); err != nil {
			f.fail("a/minus.jsonl: the flag: %v", err)
		}
	}
	if f.logB.Run.ID == "" {
		return
	}
	report, err := fired.Check(f.logB, f.row.want(f.variant))
	if err != nil {
		f.fail("b/minus.jsonl: the flag: %v", err)
		return
	}
	f.flagB = &report
}

func (f *files) checkRunB() {
	if f.observation.Run.ID == "" {
		return
	}
	deleted, ok := ghostDelete(f.observation)
	if !ok {
		f.fail("b/observation.jsonl: ghost was never deleted")
		return
	}
	f.deletedAt = deleted.Start
	if reason := wrongBefore(f.observation, deleted); reason != "" {
		f.fail("b/observation.jsonl: %s", reason)
	}
	f.checkSameDelete(deleted)
	f.checkRestartLogs(deleted)
	if f.variant == fired.Twin {
		if err := listedWhileLate(f.observation, deleted); err != nil {
			f.fail("b/observation.jsonl: %v", err)
		}
	}
}

// mustBe holds the verdicts against what the variant has to show.
func mustBe(f *files, etcd storejudge.Result, answers questions.Report) []string {
	var refusals []string
	name := "pass"
	if f.variant == fired.Break {
		name = f.row.Broken
	}
	if err := storejudge.Expect(etcd, name); err != nil {
		refusals = append(refusals, fmt.Sprintf("a %s wants %q from etcd's checker, which gave: %s",
			f.variant, name, strings.Join(strings.Fields(etcd.String()), " ")))
	}
	three := []questions.Result{answers.Confirmed, answers.Agreement, answers.InOrder}
	for i, answer := range three {
		switch {
		case f.variant != fired.Break && answer.Verdict != questions.Yes:
			refusals = append(refusals, fmt.Sprintf("a %s wants three times yes: question %d is %s: %s",
				f.variant, i+1, answer.Verdict, answer.Reason))
		case f.variant == fired.Break && answer.Verdict == questions.CannotJudge:
			refusals = append(refusals, fmt.Sprintf("a break wants every question judged: question %d is %s: %s",
				i+1, answer.Verdict, answer.Reason))
		}
	}
	isNo := func(r questions.Result) bool { return r.Verdict == questions.No }
	if f.variant == fired.Break && !slices.ContainsFunc(three, isNo) {
		refusals = append(refusals, "a break wants at least one question answered no")
	}
	return refusals
}
