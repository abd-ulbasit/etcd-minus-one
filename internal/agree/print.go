package agree

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
)

// String is what cmd/verdict run prints.
func (r Run) String() string {
	var b strings.Builder
	f := r.files
	var commits []string
	for _, c := range f.commits {
		if !slices.Contains(commits, c.value) {
			commits = append(commits, c.value)
		}
	}
	fmt.Fprintf(&b, "row %d, %s\nrun %s, commit %s\n", f.row.Number, f.variant, f.id, strings.Join(commits, " and "))
	if r.judged {
		fmt.Fprintf(&b, "etcd's checker says %s\n", r.etcd)
		for i, answer := range []questions.Result{r.answers.Confirmed, r.answers.Agreement, r.answers.InOrder} {
			fmt.Fprintf(&b, "question %d: %s", i+1, answer.Verdict)
			if answer.Reason != "" {
				fmt.Fprintf(&b, ": %s", answer.Reason)
			}
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s\ntimeline, from the confirmed delete:\n%s\n",
			healing(r.answers), strings.Join(r.timeline, "\n"))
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

func healing(answers questions.Report) string {
	switch h := answers.Healed; h.How {
	case questions.Alone:
		return fmt.Sprintf("healed alone: all rounds are right from round %d on", h.Round)
	case questions.ByRestart:
		return fmt.Sprintf("healed by the restart: all rounds are right from round %d on", h.Round)
	case questions.Never:
		return "not healed: the last round is still wrong"
	}
	// Healed is also empty when some of it could not be judged.
	for _, a := range []questions.Result{answers.Confirmed, answers.Agreement, answers.InOrder} {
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
			fmt.Fprintf(&b, "%s: %s, %s\n", run.Dir, run.files.variant, outcomeOf(run))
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
