package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
)

// history is three writes and the watch that saw them, written by hand in place of a real run.
func history() (writer, watcher report.ClientReport, stored []model.EtcdRequest) {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	header := func(revision int64) *pb.ResponseHeader { return &pb.ResponseHeader{Revision: revision} }
	h.AppendRange("/registry/a", "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	for i, key := range []string{"/registry/a", "/registry/b", "/registry/c"} {
		at := time.Duration(3 + 2*i)
		h.AppendPut(key, "v", at, at+1, &clientv3.PutResponse{Header: header(int64(2 + i))}, nil)
	}
	writer = report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	for _, op := range writer.KeyValue[1:] {
		stored = append(stored, op.Input.(model.EtcdRequest))
	}

	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2}
	response := model.WatchResponse{Revision: 4}
	for _, event := range model.NewReplay(stored).EventsForWatch(watch) {
		response.Events = append(response.Events, model.WatchEvent{PersistedEvent: event})
	}
	watcher = report.ClientReport{ClientID: 2, Watch: []model.WatchOperation{{Request: watch, Responses: []model.WatchResponse{response}}}}
	return writer, watcher, stored
}

func TestVerdictPassesTheWholeHistory(t *testing.T) {
	writer, watcher, stored := history()
	if err := verdict([]report.ClientReport{writer, watcher}, stored); err != nil {
		t.Fatal(err)
	}
}

func TestVerdictFailsWhenOneEventIsRemoved(t *testing.T) {
	writer, watcher, stored := history()
	response := &watcher.Watch[0].Responses[0]
	if len(response.Events) != 3 {
		t.Fatalf("want 3 events to start with, got %d", len(response.Events))
	}
	response.Events = slices.Delete(response.Events, 1, 2)
	err := verdict([]report.ClientReport{writer, watcher}, stored)
	if err == nil || !strings.HasPrefix(err.Error(), "watch:") {
		t.Fatalf("want the watch check to fail, got %v", err)
	}
}

func TestVerdictFailsWithNothingToJudgeAgainst(t *testing.T) {
	writer, watcher, _ := history()
	if verdict([]report.ClientReport{writer, watcher}, nil) == nil {
		t.Fatal("want an error when etcd's log is empty")
	}
}
