package questions

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var eventType = map[string]string{
	record.OpCreate: record.TypeAdded,
	record.OpUpdate: record.TypeModified,
	record.OpDelete: record.TypeDeleted,
}

// inOrder is question 3: watch 1 saw exactly the writes made after its OPEN. Each change it shows
// is a write it has not shown yet, and no other unshown write ended before that one began.
// When all it saw is right but the last ones are missing, nothing shows that they were skipped and
// not only late. Then the answer is cannot judge, and stalledAt is when the first of them began.
func (r *run) inOrder() (result Result, stalledAt int64) {
	var unshown []record.Write
	for _, w := range r.writes {
		if w.Start > r.opens[1].T {
			unshown = append(unshown, w)
		}
	}
	seen := 0
	for _, e := range r.watches[1] {
		if (e.Type != record.TypeAdded && e.Type != record.TypeModified && e.Type != record.TypeDeleted) || !ours(e.Name) {
			continue
		}
		i := slices.IndexFunc(unshown, func(w record.Write) bool {
			earlier := func(v record.Write) bool { return beganAfter(w, v) }
			return Causes(w, e) && !slices.ContainsFunc(unshown, earlier)
		})
		seen++
		if i < 0 {
			return Result{No, fmt.Sprintf("change %d of the watch is %s %s at version %s, at %d: not the next write",
				seen, e.Type, e.Name, e.Version, e.T)}, 0
		}
		unshown = slices.Delete(unshown, i, i+1)
	}
	if len(unshown) > 0 {
		missing := unshown[0]
		return Result{CannotJudge, fmt.Sprintf("the watch may have stalled: nothing after the %s of %s",
			missing.Op, missing.Name)}, missing.Start
	}
	return Result{Verdict: Yes}, 0
}

// Causes says whether the event is the one the write must cause. A delete returns no version.
// It is exported for package agree, which applies it to what the watch showed before the delete.
func Causes(w record.Write, e record.Watch) bool {
	return e.Type == eventType[w.Op] && e.Name == w.Name && (w.Version == "" || e.Version == w.Version)
}
