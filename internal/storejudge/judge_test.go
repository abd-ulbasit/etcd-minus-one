package storejudge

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
	"go.etcd.io/etcd/tests/v3/robustness/validate"
)

const (
	prefix = "/registry/configmaps/default/"
	keep   = prefix + "keep"
	ghost  = prefix + "ghost"
)

// run is a small history written by hand in place of a real one.
type run struct {
	writer, watcher report.ClientReport
	stored          []model.EtcdRequest
}

func (r *run) reports() []report.ClientReport { return []report.ClientReport{r.writer, r.watcher} }

// response is the one watch answer of a run, which the tests damage.
func (r *run) response() *model.WatchResponse { return &r.watcher.Watch[0].Responses[0] }

func header(revision int64) *pb.ResponseHeader { return &pb.ResponseHeader{Revision: revision} }

// history creates keep and ghost, deletes ghost and updates keep (revisions 2 to 5), then reads ghost as
// it was at revision 2, when it was not there yet. It has a watch that saw all four changes in one answer.
func history() *run {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keep, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	h.AppendPut(keep, "v1", 3, 4, &clientv3.PutResponse{Header: header(2)}, nil)
	h.AppendPut(ghost, "v1", 5, 6, &clientv3.PutResponse{Header: header(3)}, nil)
	h.AppendDelete(ghost, 7, 8, &clientv3.DeleteResponse{Header: header(4), Deleted: 1}, nil)
	h.AppendPut(keep, "v2", 9, 10, &clientv3.PutResponse{Header: header(5)}, nil)
	h.AppendRange(ghost, "", 2, 0, false, 11, 12, &clientv3.GetResponse{Header: header(5)}, nil)
	r := &run{writer: report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}}
	for _, op := range r.writer.KeyValue[1:5] {
		r.stored = append(r.stored, op.Input.(model.EtcdRequest))
	}

	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2}
	response := model.WatchResponse{Revision: 5, Time: time.Second}
	for _, event := range model.NewReplay(r.stored).EventsForWatch(watch) {
		response.Events = append(response.Events, model.WatchEvent{PersistedEvent: event})
	}
	r.watcher = report.ClientReport{ClientID: 2, Watch: []model.WatchOperation{{Request: watch, Responses: []model.WatchResponse{response}}}}
	return r
}

// lateRead is a read made after the writes, answered with no keys at revision answered.
// asked is the revision the read names, or 0 for the newest.
func lateRead(asked, answered int64) porcupine.Operation {
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keep, "", asked, 0, false, 20, 21, &clientv3.GetResponse{Header: header(answered)}, nil)
	return h.History.Operations()[0]
}

func drop(i int) func(*run) {
	return func(r *run) { r.response().Events = slices.Delete(r.response().Events, i, i+1) }
}

// splitTxn adds a change to two keys at one revision and sends its two events in two answers.
func splitTxn(r *run) {
	put := func(key string) model.EtcdOperation {
		return model.EtcdOperation{Type: model.PutOperation, Put: model.PutOptions{Key: key, Value: model.ToValueOrHash("t")}}
	}
	r.stored = append(r.stored, model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{
		OperationsOnSuccess: []model.EtcdOperation{put(prefix + "x"), put(prefix + "y")},
	}})
	events := model.NewReplay(r.stored).EventsForWatch(r.watcher.Watch[0].Request)
	for _, event := range events[4:] {
		r.watcher.Watch[0].Responses = append(r.watcher.Watch[0].Responses,
			model.WatchResponse{Revision: 6, Events: []model.WatchEvent{{PersistedEvent: event}}})
	}
}

// cases damage the history in one way each. They are also used to check saving and loading.
var cases = []struct {
	name   string
	damage func(*run)
	want   Result
}{
	{"whole", func(*run) {}, Result{Passed, Passed, Passed, Passed, "pass"}},
	{"middle event missing", drop(2), watchFailed("Reliable")},
	{"first event missing", drop(0), watchFailed("Resumable")},
	// Without a later message the change may only be late.
	{"last event missing", drop(3), Result{Passed, Passed, Passed, Passed, "pass"}},
	{"last event missing, then progress", func(r *run) {
		drop(3)(r)
		r.watcher.Watch[0].Responses = append(r.watcher.Watch[0].Responses, model.WatchResponse{Revision: 5, IsProgressNotify: true})
	}, watchFailed("Reliable")},
	{"swapped pair", func(r *run) {
		e := r.response().Events
		e[1], e[2] = e[2], e[1]
	}, watchFailed("Ordered")},
	{"doubled event", func(r *run) {
		r.response().Events = slices.Insert(r.response().Events, 1, r.response().Events[1])
	}, watchFailed("Unique")},
	{"progress before its events", func(r *run) {
		early := model.WatchResponse{Revision: 5, IsProgressNotify: true}
		r.watcher.Watch[0].Responses = slices.Insert(r.watcher.Watch[0].Responses, 0, early)
	}, watchFailed("Bookmarkable")},
	{"one revision in two answers", splitTxn, watchFailed("Atomic")},
	{"key outside the watch", func(r *run) { r.response().Events[0].Key = "/other" }, watchFailed("Filter")},
	{"wrong create mark", func(r *run) { r.response().Events[1].IsCreate = false }, watchFailed("IsCreate")},
	{"wrong previous value", wrongPrevValue, watchFailed("PrevKV")},
	// etcd stops at the first failing watch check, and PrevKV comes after Reliable.
	{"middle event missing and wrong previous value", func(r *run) {
		wrongPrevValue(r)
		drop(2)(r)
	}, watchFailed("Reliable")},
	{"nothing in etcd's log", func(r *run) { r.stored = nil }, Result{Passed, Passed, NotRun, NotRun, "not run"}},
	{"watch heard nothing", func(r *run) { r.watcher.Watch[0].Responses = nil }, unheard},
	{"watch answered only with an error", func(r *run) {
		r.watcher.Watch[0].Responses = []model.WatchResponse{{Error: "required revision has been compacted"}}
	}, unheard},
	{"watch answered with neither events nor progress", func(r *run) {
		r.watcher.Watch[0].Responses = []model.WatchResponse{{Revision: 5}}
	}, unheard},
	{"error after the events", func(r *run) {
		r.watcher.Watch[0].Responses = append(r.watcher.Watch[0].Responses, model.WatchResponse{Error: "lost"})
	}, unheard},
	{"a silent watch next to a good one", func(r *run) {
		r.watcher.Watch = append(r.watcher.Watch, model.WatchOperation{Request: r.watcher.Watch[0].Request})
	}, unheard},
	{"no watch at all", func(r *run) { r.watcher.Watch = nil }, unheard},
	// Without an answered read at an older revision, etcd's serializable check looks at nothing.
	{"no read at an older revision", func(r *run) { r.writer.KeyValue = r.writer.KeyValue[:5] }, unread},
	{"read at an older revision failed", func(r *run) {
		r.writer.KeyValue[5].Output = model.MaybeEtcdResponse{Error: "no answer"}
	}, unread},
	{"no proof of an empty store", func(r *run) { r.writer.KeyValue = r.writer.KeyValue[1:] },
		Result{Failed, NotRun, NotRun, NotRun, "assumptions"}},
	{"read misses a confirmed write", func(r *run) { r.writer.KeyValue = append(r.writer.KeyValue, lateRead(0, 1)) },
		Result{Passed, Failed, NotRun, NotRun, "linearization"}},
	// At revision 2 the key keep was there.
	{"old revision read is wrong", func(r *run) { r.writer.KeyValue = append(r.writer.KeyValue, lateRead(2, 5)) },
		Result{Passed, Passed, Passed, Failed, "serializable"}},
}

var (
	unheard = Result{Passed, Passed, NotRun, Passed, "not run"}
	unread  = Result{Passed, Passed, Passed, NotRun, "not run"}
)

func watchFailed(name string) Result { return Result{Passed, Passed, Failed, Passed, name} }

func wrongPrevValue(r *run) {
	r.watcher.Watch[0].Request.WithPrevKV = true
	r.response().Events[0].PrevValue = &model.ValueRevision{ModRevision: 1}
}

func TestJudgeNamesWhatWasBroken(t *testing.T) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := history()
			c.damage(r)
			got, err := Judge(r.reports(), r.stored)
			if err != nil || got != c.want {
				t.Fatalf("want %+v, got %+v, %v", c.want, got, err)
			}
		})
	}
}

func TestOtherWordingFromEtcdIsAnError(t *testing.T) {
	for _, message := range []string{
		"", "Broke Reliable - x", "broke Reliable: x", "broke Sturdy - x", "watch lost events",
		"incorrect event prevValue field",
	} {
		checked := validate.RobustnessResult{
			Assumptions:   validate.Result{Status: validate.Success},
			Linearization: validate.LinearizationResult{Result: validate.Result{Status: validate.Success}},
			Watch:         validate.Result{Status: validate.Failure, Message: message},
			Serializable:  validate.Result{Status: validate.Success},
		}
		if got, err := read(checked); err == nil {
			t.Errorf("message %q: want an error, got %+v", message, got)
		}
	}
}

func TestUnfinishedChecksAreNeverAPass(t *testing.T) {
	ok := validate.Result{Status: validate.Success}
	for status, want := range map[validate.ResultStatus]Status{
		validate.Timeout: TimedOut, validate.DeadlineExceeded: TimedOut, validate.Unknown: NotRun,
	} {
		got, err := read(validate.RobustnessResult{
			Assumptions: ok, Watch: ok, Serializable: ok,
			Linearization: validate.LinearizationResult{Result: validate.Result{Status: status}},
		})
		if err != nil || got.Linearization != want || got.Name != string(want) {
			t.Errorf("status %q: want %q, got %+v, %v", status, want, got, err)
		}
	}
	if _, err := read(validate.RobustnessResult{Assumptions: validate.Result{Status: "Maybe"}}); err == nil {
		t.Error("want an error for a status etcd does not have today")
	}
}

func TestExpectWantsExactlyThat(t *testing.T) {
	pass := Result{Passed, Passed, Passed, Passed, "pass"}
	reliable := watchFailed("Reliable")
	alsoWrong := reliable
	alsoWrong.Serializable = Failed
	for _, c := range []struct {
		got  Result
		want string
		ok   bool
	}{
		{pass, "pass", true},
		{reliable, "Reliable", true},
		{pass, "Reliable", false},
		{reliable, "pass", false},
		{watchFailed("Resumable"), "Reliable", false},
		{alsoWrong, "Reliable", false},
		{Result{Passed, Passed, NotRun, Passed, "not run"}, "pass", false},
		{Result{Passed, Passed, NotRun, Passed, "pass"}, "pass", false},
		{Result{}, "", false},
		{watchFailed("Atomic"), "Atomic", false},
	} {
		if err := Expect(c.got, c.want); (err == nil) != c.ok {
			t.Errorf("Expect(%+v, %q): got %v, want ok=%v", c.got, c.want, err, c.ok)
		}
	}
}

func TestStringSaysWhatDidNotRun(t *testing.T) {
	stopped := Result{Passed, Failed, NotRun, NotRun, "linearization"}.String()
	if want := "checks not run after linearization: watch, serializable"; !strings.Contains(stopped, want) {
		t.Errorf("want %q in:\n%s", want, stopped)
	}
	got := watchFailed("Reliable").String()
	for _, want := range []string{"name: Reliable", "watch: failed", "watch checks not run after Reliable: PrevKV"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	if got := watchFailed("PrevKV").String(); strings.Contains(got, "not run after") {
		t.Errorf("nothing comes after PrevKV:\n%s", got)
	}
}

// etcd's model panics on these, partly in goroutines of its own, where nothing can catch it.
func TestJudgeReturnsAnErrorWhereEtcdWouldPanic(t *testing.T) {
	odd := []model.EtcdOperation{{Type: "increment-operation"}}
	bad := []model.EtcdRequest{
		{},
		{Type: "surprise"},
		{Type: model.Range},
		{Type: model.Txn},
		{Type: model.LeaseGrant},
		{Type: model.LeaseRevoke},
		{Type: model.Defragment},
		{Type: model.Compact},
		{Type: model.Txn, Txn: &model.TxnRequest{OperationsOnSuccess: odd}},
		{Type: model.Txn, Txn: &model.TxnRequest{OperationsOnFailure: odd}},
	}
	for _, request := range bad {
		inLog, fromClient := history(), history()
		inLog.stored = append(inLog.stored, request)
		fromClient.writer.KeyValue[1].Input = request
		for where, r := range map[string]*run{"etcd's log": inLog, "a client": fromClient} {
			if got, err := Judge(r.reports(), r.stored); err == nil || !strings.Contains(err.Error(), "request") {
				t.Errorf("%+v from %s: want an error about the request, got %+v, %v", request, where, got, err)
			}
		}
	}
	// An event above or below everything in etcd's log makes etcd's IsCreate check panic.
	for _, revision := range []int64{7, 0} {
		r := history()
		r.response().Events = r.response().Events[:1]
		r.response().Events[0].Revision = revision
		r.response().Revision = revision
		got, err := Judge(r.reports(), r.stored)
		if err == nil && got.Name == passName {
			t.Errorf("event at revision %d: got %+v", revision, got)
		}
	}
	r := history()
	r.response().Events[3].Revision = 7
	if _, err := Judge(r.reports(), r.stored); err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Errorf("want an error that says etcd's validators panicked, got %v", err)
	}
}

// Only a read that names a revision and was answered gives the serializable check work to do.
func TestReadOlderWantsAnAnswer(t *testing.T) {
	read := lateRead(2, 5)
	unanswered := read
	unanswered.Output = nil
	for name, c := range map[string]struct {
		operation porcupine.Operation
		want      bool
	}{"answered": {read, true}, "no output": {unanswered, false}, "of the newest": {lateRead(0, 5), false}} {
		reports := []report.ClientReport{{KeyValue: []porcupine.Operation{c.operation}}}
		if got := readOlder(reports); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

// Requests are counted from 1, so that a person can find the one that was refused.
func TestTheRefusedRequestIsCountedFromOne(t *testing.T) {
	r := history()
	odd := model.EtcdRequest{Type: "surprise"}
	_, inLog := Judge(r.reports(), []model.EtcdRequest{r.stored[0], odd})
	r.writer.KeyValue[1].Input = odd
	_, fromClient := Judge(r.reports(), r.stored)
	r.writer.KeyValue[1].Input = "not a request"
	_, notOne := Judge(r.reports(), r.stored)
	for want, err := range map[string]error{
		"request 2 in etcd's log":                    inLog,
		"request 2 of client 1: unknown":             fromClient,
		"request 2 of client 1: not an etcd request": notOne,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
