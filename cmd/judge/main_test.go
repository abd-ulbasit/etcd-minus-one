package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anishathalye/porcupine"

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

// wantFailure runs the verdict and wants the named check to be the one that fails.
func wantFailure(t *testing.T, check string, writer, watcher report.ClientReport, stored []model.EtcdRequest) {
	t.Helper()
	err := verdict([]report.ClientReport{writer, watcher}, stored)
	if err == nil || !strings.HasPrefix(err.Error(), check+":") {
		t.Fatalf("want the %s check to fail, got %v", check, err)
	}
}

// lateRead is a read the writer makes after its writes, answered with no keys at revision answered.
// asked is the revision the read names, or 0 for the newest.
func lateRead(asked, answered int64) porcupine.Operation {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange("/registry/a", "", asked, 0, false, 20, 21,
		&clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: answered}}, nil)
	return h.History.Operations()[0]
}

func TestVerdictFailsWithoutProofOfAnEmptyStore(t *testing.T) {
	writer, watcher, stored := history()
	writer.KeyValue = writer.KeyValue[1:]
	wantFailure(t, "assumptions", writer, watcher, stored)
}

func TestVerdictFailsWhenAReadMissesAConfirmedWrite(t *testing.T) {
	writer, watcher, stored := history()
	writer.KeyValue = append(writer.KeyValue, lateRead(0, 1))
	wantFailure(t, "linearization", writer, watcher, stored)
}

func TestVerdictFailsWhenAnOldRevisionReadIsWrong(t *testing.T) {
	writer, watcher, stored := history()
	writer.KeyValue = append(writer.KeyValue, lateRead(2, 4)) // at revision 2 the key was there
	wantFailure(t, "serializable", writer, watcher, stored)
}
