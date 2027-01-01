package main

import (
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
)

// oneAfterAnother is a history of cluster row 5, written by hand, in which the second client sends
// its update after the first one's is back. A clean run may come out so, a twin may not.
func oneAfterAnother() *fake {
	const deploy, marker = "/registry/deployments/default/web", "/registry/configmaps/default/go"
	ids := identity.NewIDProvider()
	first, second := model.NewAppendableHistory(ids), model.NewAppendableHistory(ids)
	f, revision, clock := &fake{}, int64(1), time.Duration(0)
	write := func(h *model.AppendableHistory, key string, from int64, accepted bool) {
		// A refused write reads the key: as the first client's update left it, at revision 6.
		found := &mvccpb.KeyValue{Key: []byte(key), Value: []byte("v1"), ModRevision: 6, CreateRevision: 3, Version: 3}
		answer := &pb.ResponseOp{Response: &pb.ResponseOp_ResponseRange{
			ResponseRange: &pb.RangeResponse{Kvs: []*mvccpb.KeyValue{found}, Count: 1}}}
		if accepted {
			revision++
			answer.Response = &pb.ResponseOp_ResponsePut{ResponsePut: &pb.PutResponse{}}
		}
		value := "v1"
		if key == keep && revision > 2 {
			value = lastValue
		}
		clock += time.Second
		h.AppendTxn([]clientv3.Cmp{clientv3.Compare(clientv3.ModRevision(key), "=", from)},
			[]clientv3.Op{clientv3.OpPut(key, value)}, []clientv3.Op{clientv3.OpGet(key)}, clock, clock+time.Millisecond,
			&clientv3.TxnResponse{Header: header(revision), Succeeded: accepted, Responses: []*pb.ResponseOp{answer}}, nil)
		operations := h.History.Operations()
		f.stored = append(f.stored, operations[len(operations)-1].Input.(model.EtcdRequest))
	}
	first.AppendRange(keep, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	write(first, keep, 0, true)     // revision 2
	write(first, deploy, 0, true)   // 3
	write(first, deploy, 3, true)   // 4
	write(first, marker, 0, true)   // 5
	write(first, deploy, 4, true)   // 6
	write(second, deploy, 4, false) // it has changed
	write(second, deploy, 6, true)  // 7
	write(first, keep, 2, true)     // 8
	first.AppendRange(deploy, "", 2, 0, false, clock+time.Second, clock+2*time.Second,
		&clientv3.GetResponse{Header: header(revision)}, nil)
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2, WithPrevKV: true}
	changes := model.WatchResponse{Revision: revision, Time: time.Minute}
	for _, event := range model.NewReplay(f.stored).EventsForWatch(watch) {
		changes.Events = append(changes.Events, model.WatchEvent{PersistedEvent: event})
	}
	responses := []model.WatchResponse{changes, {Revision: revision, IsProgressNotify: true}}
	f.reports = []report.ClientReport{
		{ClientID: 1, KeyValue: first.History.Operations()},
		{ClientID: 2, Watch: []model.WatchOperation{{Request: watch, Responses: responses}}},
		{ClientID: 3, KeyValue: second.History.Operations()},
	}
	return f
}

// The program must ask the rule of the cluster row, and for the variant of the run.
func TestRunAsksTheRuleOfTheClusterRow(t *testing.T) {
	never := "cluster row 5: the second update was sent after the first came back"
	for _, c := range []struct {
		what         string
		from         *fake
		row, variant string
		want         string // part of the error, empty if the run is accepted
	}{
		{"row 1 of milestone 2", history(), "1", "twin",
			"cluster row 1: the changes of /registry/pods/default/web-0 and GO are"},
		{"one update after the other", oneAfterAnother(), "5", "clean", ""},
		{"the same as a twin", oneAfterAnother(), "5", "twin", never},
		{"the same as a break", oneAfterAnother(), "5", "break", never},
	} {
		err := run(options{clusterRow: c.row, variant: c.variant}, c.from.record)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.what, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: want an error with %q, got %v", c.what, c.want, err)
		}
	}
}
