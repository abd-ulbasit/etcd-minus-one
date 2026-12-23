package agree

// The rule of question 1 once more, for two things package questions does not tell: whether
// anything was wrong before the delete, and when the wrong answers came.

import (
	"fmt"
	"slices"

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

// wrong says what an answer shows of keep or ghost that it must not, or "".
func wrong(writes []record.Write, a record.Answer) string {
	names := []string{keep, ghost}
	if a.How == record.HowGet {
		names = []string{a.Name}
	}
	for _, name := range names {
		if name != keep && name != ghost {
			continue
		}
		version := versionIn(a.Objects, name)
		if !allowed(writes, name, version, a.Start, a.End) {
			return fmt.Sprintf("a %s shows %s at version %q", a.How, name, version)
		}
	}
	return ""
}

// allowed wants the state after the last write confirmed before start, or after a later write
// that began before end. A version of "" means not there.
func allowed(writes []record.Write, name, version string, start, end int64) bool {
	states := []string{""}
	for _, w := range writes {
		state := w.Version
		if w.Op == record.OpDelete {
			state = ""
		}
		switch {
		case w.Name != name:
		case w.End < start:
			states = []string{state}
		case w.Start < end:
			states = append(states, state)
		}
	}
	return slices.Contains(states, version)
}

func versionIn(objects record.Objects, name string) string {
	for _, object := range objects {
		if object.Name == name {
			return object.Version
		}
	}
	return ""
}

// wrongBefore says what was already wrong before the delete, or "". The break cannot be the
// cause of that.
func wrongBefore(o record.Observation, deleted record.Write) string {
	writes := o.Writes()
	for _, a := range o.Answers() {
		if reason := wrong(writes, a); reason != "" && a.Start < deleted.Start {
			return reason
		}
	}
	for _, w := range o.Watches() {
		if w.T >= deleted.Start {
			continue
		}
		switch w.Type {
		case record.TypeOpen:
			list := record.Answer{Start: w.T, End: w.T, How: record.HowList, Objects: w.Objects}
			if reason := wrong(writes, list); reason != "" {
				return "the watch began from a list in which " + reason
			}
		case record.TypeAdded, record.TypeModified, record.TypeDeleted:
			if (w.Name == keep || w.Name == ghost) && !written(writes, w) {
				return fmt.Sprintf("the watch shows %s %s, which nobody wrote", w.Type, w.Name)
			}
		}
	}
	return ""
}

// written says whether a create or update that had begun made the version the event shows.
func written(writes []record.Write, e record.Watch) bool {
	return slices.ContainsFunc(writes, func(w record.Write) bool {
		return e.Type != record.TypeDeleted && w.Name == e.Name && w.Version == e.Version && w.Start <= e.T
	})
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
		if a.How == record.HowList && a.Start >= deleted.End && a.Start < arrived {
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
