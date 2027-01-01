package cluster

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// judgeObject is the rule of question 1 for what one answer, asked at start and here at end, shows
// of one object. shown is nil when it shows that the object is not there. The order matters: an
// object or a mark that is missing is a "no" even when a write was under way at a stop of etcd. That
// write goes before a "no" about the version. So does a version that no write has, and an object of
// ours that others removed goes before every "no": then the run or the list is wrong, not only etcd.
func (r *run) judgeObject(key id, start, end int64, shown *record.Object) questions.Result {
	history := r.history[key]
	if r.removedByOthers(key, end) {
		return cannot(key.name + ", an object of ours, was removed and not by us: its marks cannot be known")
	}
	if shown == nil {
		confirmed := slices.ContainsFunc(history, func(w written) bool { return w.Confirmed < start })
		if confirmed && !mayBeGone(history, start, end) {
			return no("no " + key.name + ", which its confirmed writes left there")
		}
	} else if wrong := questions.WrongMarks(r.ours[key], *shown, start, end); wrong != "" {
		return no(wrong)
	}
	switch {
	case r.underWayAtAStop(history, end):
		return cannot("a write of " + key.name + " was under way when etcd was stopped: before or after, nobody knows")
	case shown == nil:
		return yes()
	}
	return r.judgeVersion(history, *shown, start, end)
}

// removedByOthers says whether an object that we wrote was removed more often than we asked to
// delete it. The rule of the marks knows only our own deletes, so it would want marks that went
// with the object.
func (r *run) removedByOthers(key id, end int64) bool {
	ours := r.ours[key]
	removed, deleted := 0, 0
	for _, w := range r.history[key] {
		if w.Gone && w.Asked < end {
			removed++
		}
	}
	for _, q := range ours {
		if q.Op == record.OpDelete {
			deleted++
		}
	}
	return len(ours) > 0 && removed > deleted
}

// replaced says whether a write that was confirmed before the question is later than w.
func replaced(history []written, w written, start int64) bool {
	return slices.ContainsFunc(history, func(v written) bool { return v.Confirmed < start && later(v, w) })
}

// mayBeGone says whether some removal may be the last write: it had begun, and nothing replaced it.
func mayBeGone(history []written, start, end int64) bool {
	return slices.ContainsFunc(history, func(w written) bool {
		return w.Gone && w.Asked < end && !replaced(history, w, start)
	})
}

// later says whether v came after w. Times say it when the two did not overlap. Then the numbers
// do not count: after an older copy is put back, a later write gets a lower one. When they
// overlap, the numbers say it.
func later(v, w written) bool {
	if v.Asked > w.Confirmed {
		return true
	}
	return w.Asked <= v.Confirmed && v.number.Cmp(w.number) > 0
}

// judgeVersion is the one rule for the number an object is shown at. Every write that left the
// object there with this number and had begun may be the one shown. Such a write is fine when no
// write confirmed before the question is later, and when the copy that was put back does not lack
// something that the write should include. Only if all of them agree is there an answer.
func (r *run) judgeVersion(history []written, shown record.Object, start, end int64) questions.Result {
	at := shown.Name + " at version " + shown.Version
	number, ok := numberOf(shown.Version)
	if !ok {
		return cannot(at + ", which is no number")
	}
	lacks, known, begun, fine := r.lacksAWrite(history), false, 0, 0
	for _, w := range history {
		if w.Gone || w.number.Cmp(number) != 0 {
			continue
		}
		known = true
		if w.Asked >= end {
			continue
		}
		begun++
		if !replaced(history, w, start) && !(lacks && r.afterPutBack(w)) {
			fine++
		}
	}
	switch {
	case !known:
		return cannot(at + ", which no write left it at")
	case begun == 0:
		return no(at + ", of a write that began after the answer came back")
	case fine == begun:
		return yes()
	case fine == 0:
		return no(at + ", which lacks a write of it that was confirmed before, or that the older copy lacks")
	}
	return cannot(at + ", a number of several writes of which only some would be right")
}
