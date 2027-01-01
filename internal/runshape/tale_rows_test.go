package runshape

import (
	"slices"
	"strings"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// The parts of the tales that are longer: rows 5 to 8.

// twoUpdates is what etcd stores in row 5. In the break minus takes the condition off the first
// update, which is stored after the second. In the twin the first is refused and tried again. In a
// clean run the first is stored at once and the second is refused and tried again.
func (t *tale) twoUpdates() { t.race(Ghost) }

func (t *tale) race(key string) {
	from := t.mod[key]
	sent := t.clock + time.Second
	// The first is held for 2 s in the break and the twin, the second comes half a second after it.
	// In a clean run the first is back long before that.
	later, back := sent+Apart, sent+2*time.Second
	if t.variant == fired.Clean {
		back = sent + time.Millisecond
	}
	who := t.second
	switch {
	case t.is("second after the first came back"):
		later = back + time.Millisecond
	case t.is("second as the first came back"):
		later = back
	case t.is("second too soon"):
		later = sent + Apart - time.Millisecond
	case t.is("one client"):
		who = t.writer
		if t.variant == fired.Clean {
			later = back + time.Millisecond
		} else {
			sent, back = later+time.Second, later+2*time.Second
		}
	}
	other := from
	if t.is("another revision") {
		other = from - 1
	}
	first, second := clientv3.OpPut(key, "first"), clientv3.OpPut(key, "second")
	ms := time.Millisecond
	if t.variant == fired.Clean {
		t.txn(t.writer, key, from, first, true, sent, back)
		t.txn(who, key, other, second, false, later, later+ms)
		t.txn(who, key, t.mod[key], second, true, later+2*ms, later+3*ms)
	} else {
		t.txn(who, key, other, second, true, later, later+ms)
		switch {
		case t.variant == fired.Break:
			t.alteredTxn(key, from, first, sent, back)
		default:
			t.txn(t.writer, key, from, first, false, sent, back)
			t.txn(t.writer, key, t.mod[key], first, true, back+ms, back+2*ms)
		}
	}
	t.clock = max(back, later) + time.Second
	if t.is("one update") {
		t.stored = t.stored[:len(t.stored)-1]
	}
}

// alteredTxn is an update whose condition minus removed: the client saw it accepted, and what
// etcd stored has no condition.
func (t *tale) alteredTxn(key string, from int64, op clientv3.Op, call, ret time.Duration) {
	t.txn(t.writer, key, from, op, true, call, ret)
	last := len(t.stored) - 1
	without := *t.stored[last].Txn
	without.Conditions = nil
	t.stored[last].Txn = &without
}

func (t *tale) createThenRead() {
	t.unless("no create", func() { t.put(Ghost, "v1") })
	if t.variant == fired.Break && !t.is("not deleted") {
		// minus deletes it: etcd stores that, and no client of ours is told.
		t.revision++
		t.stored = append(t.stored, model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{
			OperationsOnSuccess: []model.EtcdOperation{{Type: model.DeleteOperation,
				Delete: model.DeleteOptions{Key: Ghost}}}}})
	}
	t.unless("no read", t.read)
}

// restore is row 7, with made as the key that is created between the stops. kept is how much etcd
// had stored when the copy was made.
func (t *tale) restore(made string) {
	if t.is("create before the updates") {
		t.put(made, "v1")
	}
	kept, revision, mod := len(t.stored), t.revision, t.mod[Keep]
	for i := range 5 {
		value := "before-" + string(rune('0'+i))
		switch {
		case i == 4 && t.is("four updates"):
		case i == 4 && t.is("update before the create refused"):
			t.refused(Keep, value)
		default:
			t.put(Keep, value)
		}
	}
	if t.is("read before the create only") {
		t.get(made)
	}
	if !t.is("create before the updates") {
		t.put(made, "v1")
	}
	if t.is("copy after the create") {
		kept, revision, mod = len(t.stored), t.revision, t.mod[Keep]
	}
	switch {
	case t.is("other writes lost"):
		// As many as in the break: the create of ghost is kept, and a later write is lost instead.
		created := t.stored[len(t.stored)-1]
		t.stored, t.revision, t.mod[Keep] = append(t.stored[:kept], created), revision+1, mod
		defer t.alterLastPut()
	case t.variant == fired.Break || t.is("lost in a twin"):
		t.stored, t.revision, t.mod[Keep] = t.stored[:kept], revision, mod
	}
	t.unless("no read", func() { t.unless("read before the create only", func() { t.readOf(made) }) })
	for i := range 20 {
		value := "after-" + strings.Repeat("x", i+1)
		switch {
		case t.is("no write after the put-back"):
		case i == 19 && t.is("update after the put-back refused"):
			t.refused(Keep, value)
		default:
			t.put(Keep, value)
		}
	}
}

// refused is a put that etcd refuses: it names a revision at which the key was never written.
func (t *tale) refused(key, value string) {
	call, ret := t.next()
	t.txn(t.writer, key, 1, clientv3.OpPut(key, value), false, call, ret)
}

// alterLastPut makes etcd store another value than the client of the last write was told.
func (t *tale) alterLastPut() {
	last := len(t.stored) - 1
	altered := *t.stored[last].Txn
	altered.OperationsOnSuccess = slices.Clone(altered.OperationsOnSuccess)
	altered.OperationsOnSuccess[0].Put.Value = model.ToValueOrHash("other")
	t.stored[last].Txn = &altered
}

func (t *tale) compacted() {
	prefix, end := "/registry/configmaps/", "/registry/configmaps0"
	write := func() {
		t.unless("only keep written", func() { t.put(Ghost, "v2") })
		t.unless("only ghost written", func() { t.put(Keep, "page two") })
	}
	if t.is("written before the first list") {
		write()
	}
	if t.is("compaction before the first list") {
		t.compact(t.revision + 2) // past the revision that the list will be answered at
	}
	t.unless("no first list", func() { t.list(prefix, end, 0, nil) })
	old := t.revision
	switch {
	case t.is("only a refused write"):
		t.revision++ // somebody else wrote, and the refusal names that revision
		call, ret := t.next()
		t.txn(t.writer, Keep, 1, clientv3.OpPut(Keep, "page two"), false, call, ret)
	case !t.is("written before the first list") && !t.is("nothing written"):
		write()
	}
	compaction := func() {
		switch {
		case t.is("still there"):
			t.compact(old)
		case t.is("written before the first list"):
			t.compact(old + 1)
		case !t.is("no compaction") && !t.is("compaction before the first list"):
			t.compact(t.revision)
		}
	}
	t.unless("compaction after the second list", compaction)
	var refused error = rpctypes.ErrCompacted
	answered := t.variant == fired.Break
	if t.is("answered") || t.is("refused") {
		answered = !answered
	}
	if answered {
		refused = nil
	}
	if t.is("refused with another error") {
		refused = rpctypes.ErrTimeout
	}
	if t.is("second list to another end") {
		end = "/registry0"
	}
	if t.is("second list from another start") {
		prefix += "default/"
	}
	t.unless("no second list", func() { t.list(prefix, end, old, refused) })
	if t.is("compaction after the second list") {
		compaction()
	}
}
