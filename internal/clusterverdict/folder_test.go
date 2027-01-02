package clusterverdict

// The rest of a folder, and the writing of it with the real writers.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func klog(s float64, level, message string) string {
	return level + time.UnixMicro(at(s)).UTC().Format("0102 15:04:05.000000") + "   1 server.go:1] " + message + "\n"
}

// makeSignals has a counter that grows in every run. A break has one more, a warning and an alert.
func (f *fixture) makeSignals() {
	broken := f.variant == fired.Break
	f.metrics = record.Metrics{Run: f.run(record.PartB)}
	add := func(t float64, name, labels, value string) {
		f.metrics.Lines = append(f.metrics.Lines, record.Metric{T: at(t), Name: name, Labels: labels, Value: value})
	}
	add(0, "kubernetes_build_info", `git_version="v1.37.0"`, "1")
	for i, t := 1, 0.0; t <= f.times.apiStart; i, t = i+1, t+60 {
		add(t, "requests_total", "", fmt.Sprint(i))
		if broken && t > 500 {
			add(t, "mismatch_total", "", "1")
		}
	}
	f.log1 = klog(-60, "I", "started")
	if broken {
		f.log1 += klog(20, "W", "cache does not match")
	}
	f.log1 += klog(f.times.apiStart+1, "I", "stopping")
	f.log2 = klog(f.times.apiStart+8, "I", "started")
	f.alerts = record.Alerts{Run: f.run(record.PartB)}
	for t := 0.0; t <= f.times.end; t += 30 {
		reading := record.Reading{T: at(t), Data: true, Alerts: record.AlertList{
			{Name: "EtcdMinusOneKeepExists", State: record.AlertFiring, Object: "keep"}}}
		if broken && t > 500 {
			reading.Alerts = append(reading.Alerts, record.Alert{Name: "KubeStuck", State: record.AlertFiring,
				Object: "web"})
		}
		f.alerts.Lines = append(f.alerts.Lines, reading)
	}
}

// history is etcd's side of run A, made so that etcd's checker gives it name.
func history(name string) ([]report.ClientReport, []model.EtcdRequest) {
	const keepKey, ghostKey = "/registry/configmaps/default/keep", "/registry/configmaps/default/ghost"
	header := func(revision int64) *pb.ResponseHeader { return &pb.ResponseHeader{Revision: revision} }
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keepKey, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	h.AppendPut(keepKey, "v1", 3, 4, &clientv3.PutResponse{Header: header(2)}, nil)
	h.AppendPut(ghostKey, "v1", 5, 6, &clientv3.PutResponse{Header: header(3)}, nil)
	h.AppendDelete(ghostKey, 7, 8, &clientv3.DeleteResponse{Header: header(4), Deleted: 1}, nil)
	h.AppendPut(keepKey, "v2", 9, 10, &clientv3.PutResponse{Header: header(5)}, nil)
	h.AppendRange(ghostKey, "", 2, 0, false, 11, 12, &clientv3.GetResponse{Header: header(5)}, nil)
	writer := report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	var stored []model.EtcdRequest
	for _, op := range writer.KeyValue[1:5] {
		stored = append(stored, op.Input.(model.EtcdRequest))
	}
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2}
	var got []model.WatchEvent
	for _, e := range model.NewReplay(stored).EventsForWatch(watch) {
		got = append(got, model.WatchEvent{PersistedEvent: e})
	}
	responses := []model.WatchResponse{{Revision: 5, Time: time.Second, Events: got}}
	switch name {
	case "Reliable":
		responses[0].Events = slices.Delete(got, 2, 3)
	case "Bookmarkable":
		responses = slices.Insert(responses, 0, model.WatchResponse{Revision: 5, IsProgressNotify: true})
	case "linearization":
		writer.KeyValue = append(writer.KeyValue, lateRead())
	}
	watcher := report.ClientReport{ClientID: 2,
		Watch: []model.WatchOperation{{Request: watch, Responses: responses}}}
	return []report.ClientReport{writer, watcher}, stored
}

// lateRead is a get that misses a confirmed write.
func lateRead() porcupine.Operation {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange("/registry/configmaps/default/keep", "", 0, 0, false, 20, 21,
		&clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: 1}}, nil)
	return h.History.Operations()[0]
}

// auditLine writes an event as Kubernetes does.
func auditLine(e record.AuditEvent) string {
	stamp := func(t int64) string { return time.UnixMicro(t).UTC().Format("2006-01-02T15:04:05.000000Z07:00") }
	line := map[string]any{"stage": e.Stage, "verb": e.Verb, "requestURI": e.URI,
		"user": map[string]any{"username": e.User},
		"objectRef": map[string]any{"resource": e.Resource, "namespace": e.Namespace, "name": e.Name,
			"subresource": e.Subresource},
		"responseStatus":           map[string]any{"code": e.Code, "message": e.Message},
		"requestReceivedTimestamp": stamp(e.Start), "stageTimestamp": stamp(e.End)}
	if a := e.Answer; a != nil {
		metadata := map[string]any{"name": a.Name, "resourceVersion": a.Version, "uid": a.UID}
		if a.Deleted != 0 {
			metadata["deletionTimestamp"] = stamp(a.Deleted)
		}
		line["responseObject"] = map[string]any{"metadata": metadata}
	}
	data, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	return string(data) + "\n"
}

// writeTo makes the folder at dir.
func (f *fixture) writeTo(t testing.TB, dir string) {
	t.Helper()
	for _, sub := range []string{"a", "b"} {
		check(t, os.MkdirAll(filepath.Join(dir, sub), 0o700))
	}
	text := func(name, content string) { check(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)) }
	text("want.json", f.want)
	text("b/apiserver-1.log", "run "+f.id+"\n"+f.log1)
	text("b/apiserver-2.log", "run "+f.id+"\n"+f.log2)
	var audit strings.Builder
	for _, e := range f.audit {
		audit.WriteString(auditLine(e))
	}
	text("b/audit.jsonl", audit.String())
	writeRecord(t, dir, "a/minus.jsonl", record.MinusFile, f.logA.Run, f.logA.Lines)
	writeRecord(t, dir, "b/minus.jsonl", record.MinusFile, f.logB.Run, f.logB.Lines)
	writeRecord(t, dir, "b/cluster.jsonl", record.ClusterFile, f.run(record.PartB), f.cluster)
	writeRecord(t, dir, "b/metrics.jsonl", record.MetricsFile, f.metrics.Run, f.metrics.Lines)
	writeRecord(t, dir, "b/alerts.jsonl", record.AlertsFile, f.alerts.Run, f.alerts.Lines)
	reports, stored := history(f.name)
	result, err := storejudge.Judge(reports, stored)
	check(t, err)
	run := storejudge.Run{ID: f.id, Part: "A", Commit: commit}
	check(t, storejudge.Save(filepath.Join(dir, "a", "saved"), run, reports, stored, result))
}

func writeRecord[T record.Line](t testing.TB, dir, name string, kind record.File, run record.Run, lines []T) {
	t.Helper()
	file, err := os.Create(filepath.Join(dir, name))
	check(t, err)
	defer file.Close()
	w, err := record.NewWriter(file, kind, run)
	check(t, err)
	for _, line := range lines {
		check(t, w.Add(line))
	}
	check(t, w.End())
}
