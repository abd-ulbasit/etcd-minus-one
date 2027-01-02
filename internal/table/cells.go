package table

// What one run is told as, and what three of them make in one cell.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// cell is what three runs showed: the value they share, or each of them. Nothing is merged.
func cell(runs []agree.Facts, of func(agree.Facts) string) string {
	var values []string
	for _, run := range runs {
		values = append(values, of(run))
	}
	return shared(values)
}

// shared is the value that all share, or each of them.
func shared(values []string) string {
	if len(slices.Compact(slices.Clone(values))) == 1 {
		return fmt.Sprintf("%s in all %d", values[0], len(values))
	}
	// A value may hold commas of its own.
	return "runs disagree: " + strings.Join(values, "; ")
}

func (s Set) of(v fired.Variant) []agree.Facts {
	return slices.DeleteFunc(slices.Clone(s.Runs), func(f agree.Facts) bool { return f.Variant != v })
}

// disagrees says that the runs of a variant differ, by the same measure as verdict agree.
func (s Set) disagrees() bool {
	outcomes := map[fired.Variant]string{}
	for _, run := range s.Runs {
		if first, seen := outcomes[run.Variant]; seen && first != run.Outcome {
			return true
		}
		outcomes[run.Variant] = run.Outcome
	}
	return false
}

// slow says that a twin answered other than yes. agree lets only a no come this far.
func (s Set) slow() bool {
	return slices.ContainsFunc(s.of(fired.Twin), func(f agree.Facts) bool { return !allYes(f) })
}

func allYes(f agree.Facts) bool {
	return !slices.ContainsFunc(f.Answers, func(r questions.Result) bool { return r.Verdict != questions.Yes })
}

func question(number int) func(agree.Facts) string {
	return func(f agree.Facts) string {
		if number > len(f.Answers) {
			return "not asked"
		}
		return f.Answers[number-1].Verdict.String()
	}
}

// checker is the name etcd's checker gave, with what it did not get to check.
func checker(f agree.Facts) string {
	var missed, late []string
	for _, part := range []struct {
		name   string
		status storejudge.Status
	}{{"linearization", f.Checker.Linearization}, {"watch", f.Checker.Watch},
		{"serializable", f.Checker.Serializable}} {
		switch part.status {
		case storejudge.NotRun:
			missed = append(missed, part.name)
		case storejudge.TimedOut:
			late = append(late, part.name)
		}
	}
	// After a failed watch check etcd stops at the first promise it finds broken. Its own text says
	// which of them it did not look at.
	_, rest, _ := strings.Cut(f.Checker.String(), "watch checks not run after ")
	if _, names, ok := strings.Cut(rest, ": "); ok {
		missed = append(missed, names)
	}
	var said []string
	if len(missed) > 0 {
		said = append(said, "not run: "+strings.Join(missed, ", "))
	}
	if len(late) > 0 {
		said = append(said, "timed out: "+strings.Join(late, ", "))
	}
	if len(said) == 0 {
		return f.Checker.Name
	}
	return f.Checker.Name + " (" + strings.Join(said, "; ") + ")"
}

// healing is how the run healed, without the time.
func healing(f agree.Facts) string {
	switch f.Healed.How {
	case questions.Alone:
		return "healed alone"
	case questions.ByRestart:
		return "healed by the restart"
	case questions.Never:
		return "not healed"
	}
	// No healing is also found when rounds could not be judged. Only yes to every question about get and
	// list, which is all but question 3, says that no round was wrong.
	for i, r := range f.Answers {
		if i != 2 && r.Verdict != questions.Yes {
			return "cannot say"
		}
	}
	return "no get or list was wrong"
}

func hasHealed(f agree.Facts) bool {
	return f.Healed.How == questions.Alone || f.Healed.How == questions.ByRestart
}

// healingAndTime is one run's healing in full.
func healingAndTime(f agree.Facts) string {
	if hasHealed(f) {
		return healing(f) + ", after " + f.After.String()
	}
	return healing(f)
}

// healingCell shows every time, because two runs never take exactly as long as each other.
func healingCell(runs []agree.Facts) string {
	ways := cell(runs, healing)
	if strings.HasPrefix(ways, "runs disagree") {
		return cell(runs, healingAndTime)
	}
	var times []string
	for _, run := range runs {
		if hasHealed(run) {
			times = append(times, run.After.String())
		}
	}
	if len(times) == 0 {
		return ways
	}
	return ways + ", after " + strings.Join(times, ", ")
}

// twinAnswers is the answers of one twin, short when all are yes.
func twinAnswers(f agree.Facts) string {
	if allYes(f) {
		return "yes to all"
	}
	var each []string
	for i, r := range f.Answers {
		each = append(each, fmt.Sprintf("%d %s", i+1, r.Verdict))
	}
	return strings.Join(each, ", ")
}

// who is the cell "who noticed": only the signals that every break raised and no other run did.
func (s Set) who() string {
	lines := 0
	var metrics, alerts []string
	looked := true
	for _, signal := range s.Signals {
		switch {
		case !signal.Noticed():
		case signal.Kind == noticed.LogLine:
			lines++
		default:
			metrics = append(metrics, signal.Name)
			_, found := s.Alerts[signal.Name]
			looked = looked && found
			alerts = append(alerts, s.Alerts[signal.Name]...)
		}
	}
	slices.Sort(metrics)
	slices.Sort(alerts)
	var said []string
	if lines > 0 {
		said = append(said, fmt.Sprintf("log: %d %s", lines, map[bool]string{true: "line", false: "lines"}[lines == 1]))
	}
	if len(metrics) > 0 {
		names := "none"
		switch {
		case !looked:
			names = "not looked up"
		case len(alerts) > 0:
			names = strings.Join(slices.Compact(alerts), ", ")
		}
		said = append(said, "metrics: "+strings.Join(slices.Compact(metrics), ", "), "alerts: "+names)
	}
	if len(said) == 0 {
		return "no signal that every break and no other run raised"
	}
	return strings.Join(said, "; ")
}
