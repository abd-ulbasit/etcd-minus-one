package questions

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// confirmed is question 1: every get, list and OPEN.
func (r *run) confirmed() Result {
	for _, a := range r.answers {
		if reason := r.wrong(a); reason != "" {
			return Result{No, reason}
		}
	}
	for _, open := range r.opens[1:] {
		// An OPEN has only one time: when the watch had begun.
		for _, name := range []string{keep, ghost} {
			if version := versionIn(open.Objects, name); !r.allowed(name, version, open.T, open.T) {
				return Result{No, fmt.Sprintf("the OPEN of watch %d shows %s", open.Watch, told(name, version))}
			}
		}
	}
	return Result{Verdict: Yes}
}

// wrong says what an answer shows that it must not, or "".
func (r *run) wrong(a record.Answer) string {
	names := []string{keep, ghost}
	if a.How == record.HowGet {
		names = []string{a.Name}
	}
	for _, name := range names {
		version := versionIn(a.Objects, name)
		if ours(name) && !r.allowed(name, version, a.Start, a.End) {
			return fmt.Sprintf("a %s at %d shows %s", a.How, a.Start, told(name, version))
		}
	}
	return ""
}

// allowed says whether an answer asked for at start, and here at end, may show this version of the
// object, "" being not there. It may show the state after the last write confirmed before start,
// or after a later write that began before end.
func (r *run) allowed(name, version string, start, end int64) bool {
	states := []string{""} // before the first write it is not there
	for _, w := range r.writes {
		switch {
		case w.Name != name:
		case w.End < start:
			states = []string{w.Version}
			if w.Op == record.OpDelete {
				states = []string{""}
			}
		case w.Start < end:
			if w.Op == record.OpDelete {
				states = append(states, "")
			} else {
				states = append(states, w.Version)
			}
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

func told(name, version string) string {
	if version == "" {
		return "no " + name
	}
	return name + " at version " + version
}
