package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
)

// createdAndRead is a history written by hand in the shape of the traffic of row 6: keep and ghost are
// created (revisions 2 and 3), ghost is read and keep is updated. With lost, ghost is deleted behind
// the clients' back before the read, as minus does in the break, and the watch is told neither change.
func createdAndRead(lost bool) *fake {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keep, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	h.AppendPut(keep, "v1", 3, 4, &clientv3.PutResponse{Header: header(2)}, nil)
	h.AppendPut(ghost, "v1", 5, 6, &clientv3.PutResponse{Header: header(3)}, nil)
	read, end := &clientv3.GetResponse{Header: header(3), Count: 1}, int64(4)
	if lost {
		read, end = &clientv3.GetResponse{Header: header(4)}, 5
	} else {
		read.Kvs = []*mvccpb.KeyValue{{Key: []byte(ghost), Value: []byte("v1"), ModRevision: 3, CreateRevision: 3,
			Version: 1}}
	}
	h.AppendRange(ghost, "", 0, 0, false, 7, 8, read, nil)
	h.AppendPut(keep, lastValue, 9, 10, &clientv3.PutResponse{Header: header(end)}, nil)
	h.AppendRange(ghost, "", 2, 0, false, 11, 12, &clientv3.GetResponse{Header: header(end)}, nil)
	f := &fake{}
	writer := report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	for _, i := range []int{1, 2, 4} {
		f.stored = append(f.stored, writer.KeyValue[i].Input.(model.EtcdRequest))
	}
	if lost {
		gone := model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{OperationsOnSuccess: []model.EtcdOperation{
			{Type: model.DeleteOperation, Delete: model.DeleteOptions{Key: ghost}}}}}
		f.stored = slices.Insert(f.stored, 2, gone)
	}
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2, WithPrevKV: true}
	changes := model.WatchResponse{Revision: end, Time: time.Second}
	for _, event := range model.NewReplay(f.stored).EventsForWatch(watch) {
		if !lost || event.Key != ghost {
			changes.Events = append(changes.Events, model.WatchEvent{PersistedEvent: event})
		}
	}
	f.reports = []report.ClientReport{writer, {ClientID: 2, Watch: []model.WatchOperation{{Request: watch,
		Responses: []model.WatchResponse{changes, {Revision: end, IsProgressNotify: true}}}}}}
	return f
}

// Issue 75: with -row the run ends well only with the name of that row and variant, and only if the
// traffic came out as that row and variant need.
func TestRunWithARowWantsItsNameAndItsTraffic(t *testing.T) {
	for _, c := range []struct {
		what         string
		from         *fake
		row, variant string
		want         string // part of the error, empty if the run is accepted
	}{
		{"a break with its row's name", hidden(), "1", "break", ""},
		{"a twin that passes", history(), "1", "twin", ""},
		{"a clean run that passes", history(), "1", "clean", ""},
		{"a break that passes", history(), "1", "break", `expected "Reliable"`},
		{"a twin with its row's name", hidden(), "1", "twin", `expected "pass"`},
		{"a clean run with its row's name", hidden(), "1", "clean", `expected "pass"`},
		{"a break of row 6", createdAndRead(true), "6", "break", ""},
		{"a twin of row 6", createdAndRead(false), "6", "twin", ""},
		{"the break of row 6 as a twin", createdAndRead(true), "6", "twin", `want ["create"]`},
		{"the twin of row 6 as a break", createdAndRead(false), "6", "break", `want ["create" "delete"]`},
		{"row 1's traffic as row 2", history(), "2", "twin", `want ["create" "update" "delete"]`},
		{"row 6's traffic as row 1", createdAndRead(false), "1", "twin", "deleted 0 times"},
	} {
		err := run(options{row: c.row, variant: c.variant}, c.from.record)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.what, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: want an error with %q, got %v", c.what, c.want, err)
		}
	}
}
