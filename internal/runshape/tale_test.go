package runshape

import (
	"slices"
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

// read is the get of ghost that a rule of a row looks for.
func (t *tale) read() { t.readOf(Ghost) }

func (t *tale) readOf(made string) {
	call, ret := t.next()
	key, end, revision, err := made, "", int64(0), error(nil)
	switch {
	case t.is("read of another key"):
		key = Keep
	case t.is("read at an old revision"):
		revision = t.revision - 1
	case t.is("read is a list"):
		end = made + "0"
	case t.is("read failed"):
		err = rpctypes.ErrTimeout
	}
	t.writer.AppendRange(key, end, revision, 0, false, call, ret, &clientv3.GetResponse{Header: t.header()}, err)
}

func (t *tale) list(start, end string, revision int64, err error) {
	call, ret := t.next()
	t.writer.AppendRange(start, end, revision, 0, false, call, ret, &clientv3.GetResponse{Header: t.header()}, err)
}

func (t *tale) compact(revision int64) {
	call, ret := t.next()
	var refused error
	switch {
	case t.is("compaction refused"):
		refused = rpctypes.ErrCompacted
	case t.is("compaction not answered"):
		refused = rpctypes.ErrTimeout
	}
	t.writer.AppendCompact(revision, call, ret, &clientv3.CompactResponse{Header: t.header()}, refused)
	operations := t.writer.History.Operations()
	if !t.is("compaction not stored") {
		t.stored = append(t.stored, operations[len(operations)-1].Input.(model.EtcdRequest))
	}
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
	t.get(Keep)
	t.put(Keep, "v1")
	older := t.mod[Keep]
	if !slices.Contains([]int{3, 4, 6, 7}, number) {
		t.put(Ghost, "v1")
	}
	t.put(Keep, "v2")
	call, ret := t.next()
	t.txn(t.writer, Keep, older, clientv3.OpPut(Keep, "stale"), false, call, ret)
	t.get(Keep)
	t.list("/registry/", "/registry0", 0, nil)
	t.list("/registry/", "/registry0", older, nil)
	tales[number](t)
	t.unless("no last write", func() { t.put(Keep, LastValue) })
	return t.reports(), t.stored
}

var tales = map[int]func(*tale){
	1: func(t *tale) {
		key := Ghost
		if t.is("another key deleted") {
			key = "/registry/configmaps/default/other"
			t.put(key, "v1")
		}
		t.remove(key)
	},
	2: func(t *tale) {
		t.unless("no update", func() { t.put(Ghost, "v2") })
		if t.is("a change in between") {
			t.put(Keep, "between")
		}
		t.unless("no delete", func() { t.remove(Ghost) })
	},
	3: func(t *tale) { t.unless("no create", func() { t.put(Ghost, "v1") }) },
	4: func(t *tale) {
		t.put(Ghost, "v1")
		if t.is("updated too") {
			t.put(Ghost, "v2")
		}
	},
	5: (*tale).twoUpdates,
	6: (*tale).createThenRead,
	7: func(t *tale) { t.restore(Ghost) },
	8: (*tale).compacted,
	9: func(t *tale) {
		t.unless("no update", func() { t.put(Ghost, "v2") })
		if t.is("update not stored") {
			t.stored = t.stored[:len(t.stored)-1]
		}
		if t.is("a write before the reads") {
			t.put(Keep, "between")
		}
		t.unless("no read", t.read)
		t.unless("no read", func() { t.unless("one read", t.read) })
		if t.is("deleted after the reads") {
			t.remove(Ghost)
		}
	},
}
