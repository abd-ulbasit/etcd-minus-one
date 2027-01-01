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
			if shows := wrongShown(r.writes, open.Objects, name, open.T, open.T); shows != "" {
				return Result{No, fmt.Sprintf("the OPEN of watch %d shows %s", open.Watch, shows)}
			}
		}
	}
	return Result{Verdict: Yes}
}

// wrong says what an answer shows that it must not, or "".
func (r *run) wrong(a record.Answer) string {
	if shows := Wrong(r.writes, a); shows != "" {
		return fmt.Sprintf("a %s at %d shows %s", a.How, a.Start, shows)
	}
	return ""
}

// Wrong is the rule of question 1 for one get or list, given the writes of the run. It returns
// what the answer shows of keep or ghost that it must not, or "". It is exported so that package
// agree does not state the rule a second time.
func Wrong(writes []record.Write, a record.Answer) string {
	names := []string{keep, ghost}
	switch a.How {
	case record.HowGet:
		names = []string{a.Name}
	case record.HowPage:
		// A page is a part of the list. Page one is judged for the objects it shows, and page two,
		// which shows the past, by question 4 alone.
		names = slices.DeleteFunc(names, func(name string) bool {
			return a.Page != 1 || objectNamed(a.Objects, name).Version == ""
		})
	}
	for _, name := range names {
		// A get of another object is not judged.
		if ours(name) {
			if shows := wrongShown(writes, a.Objects, name, a.Start, a.End); shows != "" {
				return shows
			}
		}
	}
	return ""
}

// wrongShown judges what one answer or OPEN shows of one object.
func wrongShown(writes []record.Write, objects record.Objects, name string, start, end int64) string {
	object := objectNamed(objects, name)
	if !allowed(writes, name, object.Version, start, end) {
		return told(name, object.Version)
	}
	if object.Version == "" {
		return ""
	}
	return WrongMarks(writes, object, start, end)
}

// objectNamed is what these objects show of name. One that is not there has no version.
func objectNamed(objects record.Objects, name string) record.Object {
	if i := slices.IndexFunc(objects, func(o record.Object) bool { return o.Name == name }); i >= 0 {
		return objects[i]
	}
	return record.Object{Name: name}
}

// allowed says whether an answer asked for at start, and here at end, may show this version of the
// object, "" being not there. It may show the state after any write that began before end, unless
// another write of the object began after that one ended and was confirmed before start.
func allowed(writes []record.Write, name, version string, start, end int64) bool {
	confirmed := false
	for _, w := range writes {
		if w.Name != name {
			continue
		}
		confirmed = confirmed || w.End < start
		shown := w.Version
		if w.Op == record.OpDelete {
			shown = ""
		}
		replaced := func(v record.Write) bool { return v.End < start }
		if w.Start < end && shown == version && !followed(writes, w, replaced) {
			return true
		}
	}
	// Before the first write it is not there.
	return version == "" && !confirmed
}

// followed says whether ends picks a write of the same object that came after w.
func followed(writes []record.Write, w record.Write, ends func(record.Write) bool) bool {
	return slices.ContainsFunc(writes, func(v record.Write) bool {
		return v.Name == w.Name && beganAfter(v, w) && ends(v)
	})
}

// WrongMarks is the rule of the marks for an object that is shown, given the writes of the run. It
// returns what is wrong, or "". It is exported so that package cluster does not state the rule a
// second time.
//
// The object has the mark of its last confirmed create and of every update confirmed since. It may
// have the mark of any write that had begun, but none from before a confirmed delete. An answer may
// also overlap a delete and the create after it: then the version tells which of the two objects is
// shown.
func WrongMarks(writes []record.Write, object record.Object, start, end int64) string {
	deleted := func(v record.Write) bool { return v.Op == record.OpDelete && v.End < start }
	// After a later create had begun, the object shown may be the new one. It is not if its version is
	// of a write from before that create.
	renewed := func(v record.Write) bool {
		old := func(s record.Write) bool {
			return s.Name == v.Name && s.Version == object.Version && beganAfter(v, s)
		}
		return v.Op == record.OpCreate && v.Start < end && !slices.ContainsFunc(writes, old)
	}
	gone := func(v record.Write) bool { return deleted(v) || renewed(v) }
	may := map[string]bool{}
	for _, w := range writes {
		if w.Name != object.Name || w.Mark == "" {
			continue
		}
		may[w.Mark] = w.Start < end && !followed(writes, w, deleted)
		if w.End < start && !followed(writes, w, gone) && !slices.Contains(object.Marks, w.Mark) {
			return told(object.Name, object.Version) + " without the mark " + w.Mark
		}
	}
	for _, mark := range object.Marks {
		if !may[mark] {
			return told(object.Name, object.Version) + " with the mark " + mark + ", which it must not have"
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
