package agree

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
)

// String is what cmd/verdict run prints.
func (r Run) String() string {
	var b strings.Builder
	f := r.files
	var commits []string
	for _, c := range f.Commits {
		if !slices.Contains(commits, c.Value) {
			commits = append(commits, c.Value)
		}
	}
	fmt.Fprintf(&b, "row %d, %s\nrun %s, commit %s\n", f.row.Number, f.Variant, f.ID, strings.Join(commits, " and "))
	if r.judged {
		fmt.Fprintf(&b, "etcd's checker says %s\n", r.etcd)
		for i, answer := range asked(r.answers) {
			fmt.Fprintf(&b, "question %d: %s", i+1, answer.Verdict)
			if answer.Reason != "" {
				fmt.Fprintf(&b, ": %s", answer.Reason)
			}
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s\ntimeline, from the confirmed %s:\n%s\n",
			healing(r.answers, r.healedAfter, f.change.Op), f.change.Op, strings.Join(r.timeline, "\n"))
	} else {
		b.WriteString("not judged\n")
	}
	if len(r.Refusals) == 0 {
		b.WriteString("accepted: the run is what its variant must be\n")
	}
	for _, reason := range r.Refusals {
		fmt.Fprintf(&b, "refused: %s\n", reason)
	}
	return b.String()
}

func healing(answers questions.Report, after time.Duration, change string) string {
	switch h := answers.Healed; h.How {
	case questions.Alone, questions.ByRestart:
		return fmt.Sprintf("healed %s: all rounds are right from round %d on, %s after the confirmed %s",
			h.How, h.Round, after, change)
	case questions.Never:
		return "not healed: the last round is still wrong"
	}
	// Healed is also empty when some of it could not be judged.
	for _, a := range asked(answers) {
		if a.Verdict == questions.CannotJudge {
			return "healing: cannot say"
		}
	}
	return "healing: no round was wrong, so there was nothing to heal"
}

// String is what cmd/verdict agree prints.
func (a Agreement) String() string {
	var b strings.Builder
	for _, run := range a.Runs {
		if run.judged {
			fmt.Fprintf(&b, "%s: %s, %s\n", run.Dir, run.files.Variant, outcomeOf(run))
		} else {
			fmt.Fprintf(&b, "%s: not judged\n", run.Dir)
		}
	}
	for _, reason := range a.Refusals {
		fmt.Fprintf(&b, "refused: %s\n", reason)
	}
	if len(a.Refusals) == 0 {
		b.WriteString("the nine runs agree\nwho noticed:\n" + strings.Join(a.Noticed, "\n") + "\n")
	}
	return b.String()
}
