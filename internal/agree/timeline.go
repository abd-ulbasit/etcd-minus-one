package agree

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// maxCleanups keeps the timeline at 20 lines or fewer: a quick run may clean up every few
// seconds. The first and the last ones are shown.
const maxCleanups = 10

type moment struct {
	t    int64
	what string
}

// timeline tells what happened, each line with the time since the confirmed delete. Every time
// is from the files. The times of minus and of the client are from clocks of one machine.
func timeline(f *files, report fired.Report) []string {
	deleted, _ := ghostDelete(f.observation)
	moments := []moment{
		{deleted.End, "delete confirmed"},
		{report.FirstSeen, "first seen by minus"},
	}
	moments = append(moments, hiddenOrDelivered(f.logB, report)...)
	moments = append(moments, answerMoments(f.observation)...)
	moments = append(moments, cleanups(report.Compactions)...)
	slices.SortStableFunc(moments, func(a, b moment) int { return cmp.Compare(a.t, b.t) })
	var lines []string
	for _, m := range moments {
		since := (time.Duration(m.t-deleted.End) * time.Microsecond).Round(time.Millisecond)
		lines = append(lines, fmt.Sprintf("%12s  %s", since, m.what))
	}
	return lines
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
	writes := o.Writes()
	var bad []moment
	var restart record.Restart
	if restarts := restartsOf(o); len(restarts) > 0 {
		restart = restarts[0]
	}
	right := moment{}
	for _, a := range o.Answers() {
		reason := wrong(writes, a)
		if reason != "" {
			bad = append(bad, moment{a.Start, reason})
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
