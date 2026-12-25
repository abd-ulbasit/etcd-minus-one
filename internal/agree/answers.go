package agree

// What package questions does not tell: whether anything was wrong before the row's change. The rules
// themselves are those of that package.

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// deletedKeep says whether keep was deleted. No row does it, and it is the object that shows that a
// later change arrived.
func deletedKeep(o record.Observation) bool {
	return slices.ContainsFunc(o.Writes(), func(w record.Write) bool {
		return w.Name == keep && w.Op == record.OpDelete
	})
}

// wrongAnswer says what an answer shows that it must not, by question 1 or, for a page two, by
// question 4, or "". page is the rule of question 4 for the file.
func wrongAnswer(writes []record.Write, page func(record.Answer) string, a record.Answer) string {
	if shows := questions.Wrong(writes, a); shows != "" {
		return fmt.Sprintf("a %s shows %s", a.How, shows)
	}
	return page(a)
}

// refusedAsExpired is the one answer that is not OK and no failure.
func refusedAsExpired(a record.Answer) bool { return a.Page == 2 && questions.Expired(a) }

// wrongBefore says what was already wrong before the change, or "". The break cannot be the
// cause of that.
func wrongBefore(o record.Observation, change record.Write) string {
	writes, page := o.Writes(), questions.PageRule(o)
	for _, a := range o.Answers() {
		if !a.OK && !refusedAsExpired(a) && a.Start < change.Start {
			return fmt.Sprintf("a %s failed before the %s: %s", a.How, change.Op, a.Error)
		}
		if wrong := wrongAnswer(writes, page, a); wrong != "" && a.Start < change.Start {
			return fmt.Sprintf("already wrong before the %s: %s", change.Op, wrong)
		}
	}
	if reason := wrongEvents(o, change); reason != "" {
		return "already wrong before the " + change.Op + ": " + reason
	}
	return ""
}

// wrongEvents applies the rule of question 3 to what was shown before the change: a change is the
// next write that began after the OPEN of watch 1, each write is shown once, and one that was
// confirmed before the change is shown before it. A repeated or missing event would otherwise
// pass, and give a break its no.
func wrongEvents(o record.Observation, change record.Write) string {
	writes := o.Writes()
	var opened int64 // the OPEN of watch 1
	var unshown []record.Write
	for _, w := range o.Watches() {
		if w.T >= change.Start {
			continue
		}
		switch w.Type {
		case record.TypeOpen:
			list := record.Answer{Start: w.T, End: w.T, How: record.HowList, Objects: w.Objects}
			if shows := questions.Wrong(writes, list); shows != "" {
				return "the watch began from a list in which there is " + shows
			}
			if w.Watch == 1 {
				opened = w.T
				unshown = slices.DeleteFunc(slices.Clone(writes), func(write record.Write) bool {
					return write.Start <= opened || (write.Name != keep && write.Name != ghost)
				})
			}
		case record.TypeAdded, record.TypeModified, record.TypeDeleted:
			if w.Name != keep && w.Name != ghost {
				continue
			}
			if w.Watch != 1 || opened == 0 || len(unshown) == 0 || unshown[0].Start > w.T ||
				!questions.Causes(unshown[0], w) {
				return fmt.Sprintf("the watch shows %s %s at version %s, which is not the next write",
					w.Type, w.Name, w.Version)
			}
			unshown = unshown[1:]
		}
	}
	missed := func(w record.Write) bool { return w.End < change.Start }
	if i := slices.IndexFunc(unshown, missed); i >= 0 {
		return fmt.Sprintf("the watch never shows the %s of %s at version %s",
			unshown[i].Op, unshown[i].Name, unshown[i].Version)
	}
	return ""
}

// arrival is when watch 1 was told of the change, or 0.
func arrival(o record.Observation, change record.Write) int64 {
	for _, w := range o.Watches() {
		if w.Watch == 1 && questions.Causes(change, w) {
			return w.T
		}
	}
	return 0
}

// listedWhileLate says whether a list began after the change was confirmed and before the watch
// was told of it. Without one, the twin never showed what a list says while the change is late.
func listedWhileLate(o record.Observation, change record.Write) error {
	arrived := arrival(o, change)
	if arrived == 0 {
		return fmt.Errorf("the %s of ghost never arrived on the watch", change.Op)
	}
	for _, a := range o.Answers() {
		if a.OK && a.How == record.HowList && a.Start >= change.End && a.Start < arrived {
			return nil
		}
	}
	return fmt.Errorf("no list began between the confirmed %s and its arrival on the watch", change.Op)
}

func restartsOf(o record.Observation) []record.Restart {
	var restarts []record.Restart
	for _, line := range o.Lines {
		if r, ok := line.(record.Restart); ok {
			restarts = append(restarts, r)
		}
	}
	return restarts
}
