package agree

// What package questions does not tell: whether anything was wrong before the delete. The rules
// themselves are those of that package.

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// ghostDelete is the write the run is about.
func ghostDelete(o record.Observation) (record.Write, bool) {
	writes := o.Writes()
	i := slices.IndexFunc(writes, func(w record.Write) bool { return w.Name == ghost && w.Op == record.OpDelete })
	if i < 0 {
		return record.Write{}, false
	}
	return writes[i], true
}

// wrongBefore says what was already wrong before the delete, or "". The break cannot be the
// cause of that.
func wrongBefore(o record.Observation, deleted record.Write) string {
	writes := o.Writes()
	for _, a := range o.Answers() {
		if !a.OK && a.Start < deleted.Start {
			return fmt.Sprintf("a %s failed before the delete: %s", a.How, a.Error)
		}
		if shows := questions.Wrong(writes, a); shows != "" && a.Start < deleted.Start {
			return fmt.Sprintf("already wrong before the delete: a %s shows %s", a.How, shows)
		}
	}
	if reason := wrongEvents(o, deleted); reason != "" {
		return "already wrong before the delete: " + reason
	}
	return ""
}

// wrongEvents applies the rule of question 3 to what was shown before the delete: a change is the
// next write that began after the OPEN of watch 1, each write is shown once, and one that was
// confirmed before the delete is shown before it. A repeated or missing event would otherwise
// pass, and give a break its no.
func wrongEvents(o record.Observation, deleted record.Write) string {
	writes := o.Writes()
	var opened int64 // the OPEN of watch 1
	var unshown []record.Write
	for _, w := range o.Watches() {
		if w.T >= deleted.Start {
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
	missed := func(w record.Write) bool { return w.End < deleted.Start }
	if i := slices.IndexFunc(unshown, missed); i >= 0 {
		return fmt.Sprintf("the watch never shows the %s of %s at version %s",
			unshown[i].Op, unshown[i].Name, unshown[i].Version)
	}
	return ""
}

// listedWhileLate says whether a list began after the delete was confirmed and before the watch
// was told of it. Without one, the twin never showed what a list says while the change is late.
func listedWhileLate(o record.Observation, deleted record.Write) error {
	arrived := int64(0)
	for _, w := range o.Watches() {
		if w.Watch == 1 && w.Type == record.TypeDeleted && w.Name == ghost {
			arrived = w.T
			break
		}
	}
	if arrived == 0 {
		return fmt.Errorf("the delete of ghost never arrived on the watch")
	}
	for _, a := range o.Answers() {
		if a.OK && a.How == record.HowList && a.Start >= deleted.End && a.Start < arrived {
			return nil
		}
	}
	return fmt.Errorf("no list began between the confirmed delete and its arrival on the watch")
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
