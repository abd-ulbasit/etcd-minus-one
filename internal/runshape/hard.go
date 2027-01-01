package runshape

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The rules of rows 5, 7 and 8, which look at more than the changes of ghost.

// twoFromOneRevision is row 5: two clients update ghost from the same revision, half a second apart,
// and both are stored in the end.
func twoFromOneRevision(h view) error {
	if _, err := h.checkRace(Ghost, 0); err != nil {
		return err
	}
	return h.wantChanges("create", "update", "update")
}

// checkRace looks at the updates of the key that were sent after the time since. Where minus holds
// the first, the second was sent before it was back. In a clean run nothing holds the first, so it
// is normally back by then. It returns the revision that both name.
func (h view) checkRace(key string, since int64) (int64, error) {
	var writes []request // also a refused one
	for _, r := range h.requests {
		if _, put := r.putOf(key); put && r.from() > 0 && r.call > since {
			writes = append(writes, r)
		}
	}
	other := slices.IndexFunc(writes, func(r request) bool { return r.client != writes[0].client })
	if other < 0 {
		return 0, fmt.Errorf("only one client updated %s", key)
	}
	first, second := writes[0], writes[other]
	switch {
	case first.from() != second.from():
		return 0, fmt.Errorf("the two updates start from revisions %d and %d, not from one", first.from(), second.from())
	case second.call-first.call < Apart.Nanoseconds():
		return 0, fmt.Errorf("the second update was sent less than %v after the first", Apart)
	case h.variant != fired.Clean && second.call >= first.ret:
		return 0, errors.New("the second update was sent after the first came back, so they were never both in flight")
	}
	return first.from(), nil
}

// restored is row 7, and made is the key that is created between the two stops. After the old copy is
// put back, what etcd stored no longer holds what was written after that copy was made: that is all
// that says where the copy was. So in the break exactly the 5 updates of keep and the create of made
// are missing. In a twin or a clean run nothing is, and where their copy was made cannot be seen here.
func restored(h view, made string) error {
	created := slices.IndexFunc(h.requests, func(r request) bool { return r.wrote(made) })
	if created < 0 {
		return fmt.Errorf("no client was told that %s was created", made)
	}
	between := 0
	for _, r := range h.requests[:created] {
		if put, _ := r.putOf(Keep); r.wrote(Keep) && strings.HasPrefix(put.Value.Value, "before-") {
			between++
		}
	}
	if between != 5 {
		return fmt.Errorf("%d of the 5 updates of %s between the copy and the create of %s", between, Keep, made)
	}
	if err := h.checkGoneOn(created, made); err != nil {
		return err
	}
	return h.checkLost(made)
}

// checkGoneOn wants the read of made that follows the put-back, and the 20 writes of keep after it.
func (h view) checkGoneOn(created int, made string) error {
	rest := h.requests[created+1:]
	read := slices.IndexFunc(rest, func(r request) bool { return r.got(made) })
	if read < 0 {
		return fmt.Errorf("no read of %s after its create", made)
	}
	writes := 0
	for _, r := range rest[read+1:] {
		if put, _ := r.putOf(Keep); r.wrote(Keep) && put.Value != model.ToValueOrHash(LastValue) {
			writes++
		}
	}
	if writes != 20 {
		return fmt.Errorf("%d writes of %s after the put-back, want 20", writes, Keep)
	}
	return nil
}

// checkLost compares what the clients were told was written with what etcd stored. Every put of
// the traffic has a value of its own on its key, or is the same write twice.
func (h view) checkLost(made string) error {
	kept := map[model.PutOptions]bool{}
	for _, event := range h.changes {
		kept[model.PutOptions{Key: event.Key, Value: event.Value}] = true
	}
	var lost []string
	for _, r := range h.requests {
		for _, key := range []string{Keep, made} {
			put, _ := r.putOf(key)
			if r.wrote(key) && !kept[put] {
				lost = append(lost, key+"="+put.Value.Value)
			}
		}
	}
	var want []string
	if h.variant == fired.Break {
		for i := range 5 {
			want = append(want, fmt.Sprintf("%s=before-%d", Keep, i))
		}
		want = append(want, made+"=v1")
	}
	if !slices.Equal(lost, want) {
		return fmt.Errorf("confirmed writes that etcd did not keep: %q, want %q", lost, want)
	}
	return nil
}

// oldListAfterCompaction is row 8: a list, a write under it, a compaction past its revision, and
// the list again at that revision. etcd refuses it, and only the break gets an answer.
func oldListAfterCompaction(h view) error {
	row, err := rows.ByNumber(8)
	if err != nil {
		return err
	}
	prefix, end := row.Target, clientv3.GetPrefixRangeEnd(row.Target)
	lists := func(r request, revision int64) bool {
		return r.in.Type == model.Range && r.in.Range.Start == prefix && r.in.Range.End == end &&
			r.in.Range.Revision == revision
	}
	one := slices.IndexFunc(h.requests, func(r request) bool { return lists(r, 0) && r.out.Error == "" })
	if one < 0 {
		return fmt.Errorf("no list of %s", prefix)
	}
	old := h.requests[one].out.Revision
	two := slices.IndexFunc(h.requests[one:], func(r request) bool { return lists(r, old) })
	if old == 0 || two < 0 {
		return fmt.Errorf("no second list of %s at revision %d", prefix, old)
	}
	between := h.requests[one : one+two]
	written := func(r request) bool { return (r.wrote(Keep) || r.wrote(Ghost)) && r.out.Revision > old }
	gone := func(r model.EtcdRequest) bool { return r.Type == model.Compact && r.Compact.Revision > old }
	// etcd's client records a compaction that etcd refused as answered, with the refusal beside it.
	compacted := func(r request) bool { return gone(r.in) && r.out.Error == "" && r.out.ClientError == "" }
	switch {
	case !slices.ContainsFunc(between, written):
		return fmt.Errorf("nothing under %s was written after the list at revision %d", prefix, old)
	case !slices.ContainsFunc(between, compacted) || !slices.ContainsFunc(h.stored, gone):
		return fmt.Errorf("no compaction past revision %d, so the old list is still there", old)
	}
	return checkSecondList(h.variant, h.requests[one+two].out.Error)
}

func checkSecondList(variant fired.Variant, refusal string) error {
	switch {
	case variant == fired.Break && refusal != "":
		return fmt.Errorf("in the break the old list is answered, but it was refused: %s", refusal)
	case variant != fired.Break && refusal != rpctypes.ErrCompacted.Error():
		return fmt.Errorf("want the old list refused as compacted, got %q", refusal)
	}
	return nil
}
