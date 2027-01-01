package agree

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// maxCleanups keeps the timeline at 20 lines or fewer: a quick run may clean up every few
// seconds. The first and the last ones are shown.
const maxCleanups = 10

type moment struct {
	t    int64
	what string
}

// timeline tells what happened, each line with the time since the confirmed change. Every time
// is from the files. The times of minus and of the client are from clocks of one machine.
func timeline(f *files, report fired.Report, healed questions.Healed) []string {
	seen := "first seen by minus"
	if sawARefusal(f.row) {
		seen = "first refusal seen by minus"
	}
	moments := []moment{{f.change.End, f.change.Op + " confirmed"}, {report.FirstSeen, seen}}
	moments = append(moments, hiddenOrDelivered(f.LogB, report)...)
	moments = append(moments, answerMoments(f.Observation)...)
	if healed.Round > 0 {
		moments = append(moments, moment{roundStart(f.Observation, healed.Round),
			fmt.Sprintf("all rounds are right from round %d on", healed.Round)})
	}
	moments = append(moments, cleanups(report.Compactions)...)
	slices.SortStableFunc(moments, func(a, b moment) int { return cmp.Compare(a.t, b.t) })
	var lines []string
	for _, m := range moments {
		lines = append(lines, fmt.Sprintf("%12s  %s", sinceChange(f.change, m.t), m.what))
	}
	return lines
}

func sinceChange(change record.Write, t int64) time.Duration {
	return (time.Duration(t-change.End) * time.Microsecond).Round(time.Millisecond)
}

// roundStart is when the first answer of a round was asked for, or 0 when there is no such round.
func roundStart(o record.Observation, round int) int64 {
	for _, a := range o.Answers() {
		if a.Round == round {
			return a.Start
		}
	}
	return 0
}

func hiddenOrDelivered(log record.Log, report fired.Report) []moment {
	for _, m := range log.Messages() {
		if m.Did == record.DidHid {
			return []moment{{m.TIn, "hidden by minus"}}
		}
	}
	if len(report.Got) == 0 {
		return nil
	}
	first := slices.MinFunc(report.Got, func(a, b fired.Got) int { return cmp.Compare(a.T, b.T) })
	return []moment{{first.T, "delivered to a watch"}}
}

func answerMoments(o record.Observation) []moment {
	writes, page := o.Writes(), questions.PageRule(o)
	var bad, gone []moment
	var restart record.Restart
	if restarts := restartsOf(o); len(restarts) > 0 {
		restart = restarts[0]
	}
	right := moment{}
	// The client writes an answer when it comes back, so one asked earlier may stand later.
	answers := o.Answers()
	slices.SortStableFunc(answers, func(a, b record.Answer) int { return cmp.Compare(a.Start, b.Start) })
	for _, a := range answers {
		if refusedAsExpired(a) {
			gone = append(gone, moment{a.Start, "first page two refused as expired"})
		}
		if !a.OK {
			continue // it showed nothing: it is a refused page two, or question 1 says that it failed
		}
		if wrong := wrongAnswer(writes, page, a); wrong != "" {
			bad = append(bad, moment{a.Start, wrong})
		} else if right.t == 0 && restart.Ready != 0 && a.Start >= restart.Ready && a.How == record.HowList {
			right = moment{a.Start, "first right list after the restart"}
		}
	}
	moments := []moment{{restart.Start, "restart of the API server"}}
	if len(bad) > 0 {
		first, last := bad[0], bad[len(bad)-1]
		moments = append(moments, moment{first.t, "first wrong answer: " + first.what},
			moment{last.t, "last wrong answer: " + last.what})
	}
	if right.t != 0 {
		moments = append(moments, right)
	}
	if len(gone) > 0 {
		moments = append(moments, gone[0])
	}
	return moments
}

func cleanups(times []int64) []moment {
	var moments []moment
	for _, t := range times {
		moments = append(moments, moment{t, "history clean-up"})
	}
	if hidden := len(moments) - maxCleanups; hidden > 0 {
		half := maxCleanups / 2
		gap := moment{moments[half].t, fmt.Sprintf("history clean-up, and %d more not shown", hidden)}
		moments = slices.Concat(moments[:half], []moment{gap}, moments[half+hidden+1:])
	}
	return moments
}
