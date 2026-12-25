package main

import (
	"slices"
	"strings"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// tale writes by hand what a run of a row leaves: what the two writers were told and what etcd
// stored. mistake names the one thing that is done wrong on purpose.
type tale struct {
	mistake        string
	variant        fired.Variant
	writer, second *model.AppendableHistory
	clock          time.Duration
	revision       int64
	mod            map[string]int64
	stored         []model.EtcdRequest
}

func newTale(variant fired.Variant, mistake string) *tale {
	ids := identity.NewIDProvider()
	return &tale{mistake: mistake, variant: variant, revision: 1, mod: map[string]int64{},
		writer: model.NewAppendableHistory(ids), second: model.NewAppendableHistory(ids)}
}

func (t *tale) header() *pb.ResponseHeader { return &pb.ResponseHeader{Revision: t.revision} }

// next is the time of a request that begins after all before it.
func (t *tale) next() (call, ret time.Duration) {
	t.clock += time.Second
	return t.clock, t.clock + time.Millisecond
}

func (t *tale) get(key string) {
	call, ret := t.next()
	t.writer.AppendRange(key, "", 0, 0, false, call, ret, &clientv3.GetResponse{Header: t.header()}, nil)
}

func (t *tale) list(start, end string, revision int64, err error) {
	call, ret := t.next()
	t.writer.AppendRange(start, end, revision, 0, false, call, ret, &clientv3.GetResponse{Header: t.header()}, err)
}

func (t *tale) compact(revision int64) {
	call, ret := t.next()
	t.writer.AppendCompact(revision, call, ret, &clientv3.CompactResponse{Header: t.header()}, nil)
	operations := t.writer.History.Operations()
	t.stored = append(t.stored, operations[len(operations)-1].Input.(model.EtcdRequest))
}

// txn records "if key is at from then op" of one writer, accepted or refused, and etcd's entry.
func (t *tale) txn(who *model.AppendableHistory, key string, from int64, op clientv3.Op, accepted bool,
	call, ret time.Duration,
) {
	answer := &pb.ResponseOp{Response: &pb.ResponseOp_ResponsePut{ResponsePut: &pb.PutResponse{}}}
	if op.IsDelete() {
		answer.Response = &pb.ResponseOp_ResponseDeleteRange{ResponseDeleteRange: &pb.DeleteRangeResponse{Deleted: 1}}
	}
	if accepted {
		t.revision++
		t.mod[key] = t.revision
	} else {
		answer.Response = &pb.ResponseOp_ResponseRange{ResponseRange: &pb.RangeResponse{}}
	}
	who.AppendTxn([]clientv3.Cmp{clientv3.Compare(clientv3.ModRevision(key), "=", from)},
		[]clientv3.Op{op}, []clientv3.Op{clientv3.OpGet(key)}, call, ret,
		&clientv3.TxnResponse{Header: t.header(), Succeeded: accepted, Responses: []*pb.ResponseOp{answer}}, nil)
	operations := who.History.Operations()
	t.stored = append(t.stored, operations[len(operations)-1].Input.(model.EtcdRequest))
}

func (t *tale) write(key string, op clientv3.Op) {
	call, ret := t.next()
	t.txn(t.writer, key, t.mod[key], op, true, call, ret)
}

func (t *tale) put(key, value string) { t.write(key, clientv3.OpPut(key, value)) }
func (t *tale) remove(key string)     { t.write(key, clientv3.OpDelete(key)) }

// is says whether this is the mistake to make, and unless does a step that the mistake leaves out.
func (t *tale) is(mistake string) bool { return t.mistake == mistake }

func (t *tale) unless(mistake string, step func()) {
	if !t.is(mistake) {
		step()
	}
}

// reports is what the run leaves: the writer, a watcher that got every change and then a progress
// message, and the second writer if it wrote.
func (t *tale) reports() []report.ClientReport {
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2, WithPrevKV: true}
	changes := model.WatchResponse{Revision: t.revision}
	for _, event := range model.NewReplay(t.stored).EventsForWatch(watch) {
		changes.Events = append(changes.Events, model.WatchEvent{PersistedEvent: event})
	}
	responses := []model.WatchResponse{changes, {Revision: t.revision, IsProgressNotify: true}}
	reports := []report.ClientReport{
		{ClientID: 1, KeyValue: t.writer.History.Operations()},
		{ClientID: 2, Watch: []model.WatchOperation{{Request: watch, Responses: responses}}},
	}
	if second := t.second.History.Operations(); len(second) > 0 {
		reports = append(reports, report.ClientReport{ClientID: 3, KeyValue: second})
	}
	return reports
}

// tell writes the whole tale of a row: the frame of every run around the row's part.
func tell(number int, variant fired.Variant, mistake string) ([]report.ClientReport, []model.EtcdRequest) {
	t := newTale(variant, mistake)
	t.get(keep)
	t.put(keep, "v1")
	older := t.mod[keep]
	if !slices.Contains([]int{3, 4, 6, 7}, number) {
		t.put(ghost, "v1")
	}
	t.put(keep, "v2")
	call, ret := t.next()
	t.txn(t.writer, keep, older, clientv3.OpPut(keep, "stale"), false, call, ret)
	t.get(keep)
	t.list("/registry/", "/registry0", 0, nil)
	t.list("/registry/", "/registry0", older, nil)
	tales[number](t)
	t.unless("no last write", func() { t.put(keep, lastValue) })
	return t.reports(), t.stored
}

var tales = map[int]func(*tale){
	1: func(t *tale) { t.remove(ghost) },
	2: func(t *tale) {
		t.unless("no update", func() { t.put(ghost, "v2") })
		if t.is("a change in between") {
			t.put(keep, "between")
		}
		t.unless("no delete", func() { t.remove(ghost) })
	},
	3: func(t *tale) { t.unless("no create", func() { t.put(ghost, "v1") }) },
	4: func(t *tale) {
		t.put(ghost, "v1")
		if t.is("updated too") {
			t.put(ghost, "v2")
		}
	},
	5: (*tale).twoUpdates,
	6: (*tale).createThenRead,
	7: (*tale).restore,
	8: (*tale).compacted,
	9: func(t *tale) {
		t.unless("no update", func() { t.put(ghost, "v2") })
		if t.is("a write before the reads") {
			t.put(keep, "between")
		}
		t.unless("no read", func() { t.get(ghost) })
		t.unless("no read", func() { t.unless("one read", func() { t.get(ghost) }) })
	},
}

// twoUpdates is what etcd stores in row 5. In the break minus takes the condition off the first
// update, which is stored after the second. In the twin the first is refused and tried again. In a
// clean run the first is stored at once and the second is refused and tried again.
func (t *tale) twoUpdates() {
	from := t.mod[ghost]
	sent := t.clock + time.Second
	// The first is held for 2 s in the break and the twin, the second comes half a second after it.
	// In a clean run the first is back long before that.
	later, back := sent+apart, sent+2*time.Second
	if t.variant == fired.Clean {
		back = sent + time.Millisecond
	}
	who := t.second
	switch {
	case t.is("second after the first came back"):
		later = back + time.Millisecond
	case t.is("second too soon"):
		later = sent + apart - time.Millisecond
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
	first, second := clientv3.OpPut(ghost, "first"), clientv3.OpPut(ghost, "second")
	ms := time.Millisecond
	if t.variant == fired.Clean {
		t.txn(t.writer, ghost, from, first, true, sent, back)
		t.txn(who, ghost, other, second, false, later, later+ms)
		t.txn(who, ghost, t.mod[ghost], second, true, later+2*ms, later+3*ms)
	} else {
		t.txn(who, ghost, other, second, true, later, later+ms)
		switch {
		case t.variant == fired.Break:
			t.alteredTxn(ghost, from, first, sent, back)
		default:
			t.txn(t.writer, ghost, from, first, false, sent, back)
			t.txn(t.writer, ghost, t.mod[ghost], first, true, back+ms, back+2*ms)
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
	t.unless("no create", func() { t.put(ghost, "v1") })
	if t.variant == fired.Break && !t.is("not deleted") {
		// minus deletes it: etcd stores that, and no client of ours is told.
		t.revision++
		t.stored = append(t.stored, model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{
			OperationsOnSuccess: []model.EtcdOperation{{Type: model.DeleteOperation,
				Delete: model.DeleteOptions{Key: ghost}}}}})
	}
	t.unless("no read", func() { t.get(ghost) })
}

// restore is row 7. kept is how much etcd had stored when the copy was made.
func (t *tale) restore() {
	if t.is("create before the updates") {
		t.put(ghost, "v1")
	}
	kept, revision, mod := len(t.stored), t.revision, t.mod[keep]
	for i := range 5 {
		if i < 4 || !t.is("four updates") {
			t.put(keep, "before-"+string(rune('0'+i)))
		}
	}
	if !t.is("create before the updates") {
		t.put(ghost, "v1")
	}
	if t.is("copy after the create") {
		kept, revision, mod = len(t.stored), t.revision, t.mod[keep]
	}
	if t.variant == fired.Break {
		t.stored, t.revision, t.mod[keep] = t.stored[:kept], revision, mod
	}
	t.unless("no read", func() { t.get(ghost) })
	for i := range 20 {
		if !t.is("no write after the put-back") {
			t.put(keep, "after-"+strings.Repeat("x", i+1))
		}
	}
}

func (t *tale) compacted() {
	prefix, end := "/registry/configmaps/", "/registry/configmaps0"
	t.unless("no first list", func() { t.list(prefix, end, 0, nil) })
	old := t.revision
	t.unless("nothing written", func() { t.put(ghost, "v2"); t.put(keep, "page two") })
	switch {
	case t.is("still there"):
		t.compact(old)
	case !t.is("no compaction"):
		t.compact(t.revision)
	}
	var refused error = rpctypes.ErrCompacted
	answered := t.variant == fired.Break
	if t.is("answered") || t.is("refused") {
		answered = !answered
	}
	if answered {
		refused = nil
	}
	t.unless("no second list", func() { t.list(prefix, end, old, refused) })
}
