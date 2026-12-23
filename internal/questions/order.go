package questions

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var eventType = map[string]string{
	record.OpCreate: record.TypeAdded,
	record.OpUpdate: record.TypeModified,
	record.OpDelete: record.TypeDeleted,
}

// inOrder is question 3: watch 1 saw exactly the writes made after its OPEN, in their order.
// When all it saw is right but the last ones are missing, nothing shows that they were skipped and
// not only late. Then the answer is cannot judge, and stalledAt is when the first of them began.
func (r *run) inOrder() (result Result, stalledAt int64) {
	var want []record.Write
	for _, w := range r.writes {
		if w.Start > r.opens[1].T {
			want = append(want, w)
		}
	}
	seen := 0
	for _, e := range r.watches[1] {
		if (e.Type != record.TypeAdded && e.Type != record.TypeModified && e.Type != record.TypeDeleted) || !ours(e.Name) {
			continue
		}
		if seen == len(want) || !causedBy(e, want[seen]) {
			return Result{No, fmt.Sprintf("change %d of the watch is %s %s at version %s, at %d: not the next write",
				seen+1, e.Type, e.Name, e.Version, e.T)}, 0
		}
		seen++
	}
	if seen < len(want) {
		missing := want[seen]
		return Result{CannotJudge, fmt.Sprintf("the watch may have stalled: nothing after the %s of %s",
			missing.Op, missing.Name)}, missing.Start
	}
	return Result{Verdict: Yes}, 0
}

// causedBy says whether the event is the one the write must cause. A delete returns no version.
func causedBy(e record.Watch, w record.Write) bool {
	return e.Type == eventType[w.Op] && e.Name == w.Name && (w.Version == "" || e.Version == w.Version)
}
