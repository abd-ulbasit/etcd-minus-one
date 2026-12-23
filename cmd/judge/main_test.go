package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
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

func TestRunRefusesBadFlagsBeforeItDoesAnything(t *testing.T) {
	for _, c := range []struct {
		options options
		want    string
	}{
		{options{expect: "Ordered"}, "cannot expect"},
		{options{expect: "pass", save: "out"}, "-run"},
		{options{expect: "pass", load: "in", save: "out", runID: "1"}, "-load"},
		{options{expect: "pass", load: "no-such-folder"}, "no-such-folder"},
		{options{expect: "pass", runID: "1"}, "-run"},
		{options{expect: "pass", load: "in", runID: "1"}, "-run"},
	} {
		if err := run(c.options, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: want an error with %q, got %v", c.options, c.want, err)
		}
	}
}

func TestCommitSaysWhenItIsNotKnownOrNotClean(t *testing.T) {
	setting := func(key, value string) debug.BuildSetting { return debug.BuildSetting{Key: key, Value: value} }
	for want, settings := range map[string][]debug.BuildSetting{
		"unknown":      nil,
		"abc":          {setting("vcs.revision", "abc"), setting("vcs.modified", "false")},
		"abc-modified": {setting("vcs.modified", "true"), setting("vcs.revision", "abc")},
	} {
		if got := commitFrom(settings); got != want {
			t.Errorf("want %q, got %q", want, got)
		}
	}
}

// fake is a history written by hand in the shape of the real traffic: keep and ghost are created (revisions
// 2 and 3), ghost is deleted (4), keep is updated (5) and ghost is read as it was at revision 2. A watch sees
// every change and then a progress message.
type fake struct {
	reports []report.ClientReport
	stored  []model.EtcdRequest
}

func (f *fake) record(string, string) ([]report.ClientReport, []model.EtcdRequest, error) {
	return f.reports, f.stored, nil
}

func (f *fake) responses() *[]model.WatchResponse { return &f.reports[1].Watch[0].Responses }

func history() *fake {
	header := func(revision int64) *pb.ResponseHeader { return &pb.ResponseHeader{Revision: revision} }
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendRange(keep, "", 0, 0, false, 1, 2, &clientv3.GetResponse{Header: header(1)}, nil)
	h.AppendPut(keep, "v1", 3, 4, &clientv3.PutResponse{Header: header(2)}, nil)
	h.AppendPut(ghost, "v1", 5, 6, &clientv3.PutResponse{Header: header(3)}, nil)
	h.AppendDelete(ghost, 7, 8, &clientv3.DeleteResponse{Header: header(4), Deleted: 1}, nil)
	h.AppendPut(keep, "v2", 9, 10, &clientv3.PutResponse{Header: header(5)}, nil)
	h.AppendRange(ghost, "", 2, 0, false, 11, 12, &clientv3.GetResponse{Header: header(5)}, nil)
	f := &fake{}
	writer := report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	for _, op := range writer.KeyValue[1:5] {
		f.stored = append(f.stored, op.Input.(model.EtcdRequest))
	}
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 2, WithPrevKV: true}
	changes := model.WatchResponse{Revision: 5, Time: time.Second}
	for _, event := range model.NewReplay(f.stored).EventsForWatch(watch) {
		changes.Events = append(changes.Events, model.WatchEvent{PersistedEvent: event})
	}
	responses := []model.WatchResponse{changes, {Revision: 5, IsProgressNotify: true}}
	f.reports = []report.ClientReport{writer,
		{ClientID: 2, Watch: []model.WatchOperation{{Request: watch, Responses: responses}}}}
	return f
}

// hidden is a history whose watch never got the delete of ghost.
func hidden() *fake {
	f := history()
	changes := &(*f.responses())[0]
	changes.Events = slices.Delete(changes.Events, 2, 3)
	return f
}

// The exit code of this command is what run returns, so each verdict is tried against each expectation.
func TestRunFailsUnlessTheVerdictIsTheExpectedOne(t *testing.T) {
	for _, c := range []struct {
		from   *fake
		expect string
		ok     bool
	}{
		{history(), "pass", true},
		{history(), "Reliable", false},
		{hidden(), "pass", false},
		{hidden(), "Reliable", true},
	} {
		dir := filepath.Join(t.TempDir(), "out")
		fresh := options{expect: c.expect, save: dir, runID: "1"}
		if err := run(fresh, c.from.record); (err == nil) != c.ok {
			t.Errorf("a new run, expecting %s: got %v, want ok=%v", c.expect, err, c.ok)
		}
		if err := run(options{expect: c.expect, load: dir}, nil); (err == nil) != c.ok {
			t.Errorf("a saved run, expecting %s: got %v, want ok=%v", c.expect, err, c.ok)
		}
	}
}

func TestRunFailsWhenItCannotRecordOrSave(t *testing.T) {
	used := t.TempDir()
	if err := os.WriteFile(filepath.Join(used, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(options{expect: "pass", save: used, runID: "1"}, history().record)
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("want the error from saving, got %v", err)
	}
	broken := func(string, string) ([]report.ClientReport, []model.EtcdRequest, error) {
		return nil, nil, errors.New("no etcd")
	}
	if err := run(options{expect: "pass"}, broken); err == nil || !strings.Contains(err.Error(), "no etcd") {
		t.Errorf("want the error from recording, got %v", err)
	}
}

func TestRunRefusesTrafficWithoutItsShape(t *testing.T) {
	progress := func(f *fake, revision int64) {
		(*f.responses())[1] = model.WatchResponse{Revision: revision, IsProgressNotify: true}
	}
	request := func(f *fake) *model.WatchRequest { return &f.reports[1].Watch[0].Request }
	for name, c := range map[string]struct {
		damage func(*fake)
		want   string
	}{
		"no write after the delete": {func(f *fake) { f.stored = f.stored[:3] }, "after the delete"},
		"ghost is never deleted":    {func(f *fake) { f.stored = slices.Delete(f.stored, 2, 3) }, "deleted 0 times"},
		"ghost deleted twice": {func(f *fake) {
			f.stored = append(f.stored, f.stored[1], f.stored[2])
		}, "deleted 2 times"},
		"one change before the delete": {func(f *fake) { f.stored = f.stored[1:] }, "before the delete"},
		"no progress message":          {func(f *fake) { *f.responses() = (*f.responses())[:1] }, "progress"},
		"progress from too early":      {func(f *fake) { progress(f, 4) }, "progress"},
		"no read at an older revision": {func(f *fake) { f.reports[0].KeyValue = f.reports[0].KeyValue[:5] }, "not run"},
		"no previous values":           {func(f *fake) { request(f).WithPrevKV = false }, "previous values"},
		"watch of keep alone":          {func(f *fake) { request(f).Key, request(f).WithPrefix = keep, false }, "every change"},
		"watch of ghost alone":         {func(f *fake) { request(f).Key, request(f).WithPrefix = ghost, false }, "every change"},
		"watch after the first change": {func(f *fake) { request(f).Revision = 3 }, "every change"},
		"watch after the delete":       {func(f *fake) { request(f).Revision = 5 }, "every change"},
		"watch from now":               {func(f *fake) { request(f).Revision = 0 }, "no fixed revision"},
	} {
		f := history()
		c.damage(f)
		if err := run(options{expect: "pass"}, f.record); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error with %q, got %v", name, c.want, err)
		}
	}
}

// A watch that times out is closed at the same moment, so both can be seen first. Try often.
func TestCaughtUpSaysWhyTheWatchStopped(t *testing.T) {
	ask := func(context.Context) error { return nil }
	closed := make(chan clientv3.WatchResponse)
	close(closed)
	over, cancel := context.WithCancel(context.Background())
	cancel()
	for range 100 {
		err := caughtUp(over, ask, closed, 5)
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "never caught up with revision 5") {
			t.Fatalf("time is over: got %v", err)
		}
	}
	err := caughtUp(context.Background(), ask, closed, 5)
	if err == nil || !strings.Contains(err.Error(), "closed without an error before revision 5") {
		t.Errorf("closed by itself: got %v", err)
	}
}

func TestCaughtUpWaitsForAProgressMessageThatCoversTheLastWrite(t *testing.T) {
	progress := func(revision int64) clientv3.WatchResponse {
		return clientv3.WatchResponse{Header: &pb.ResponseHeader{Revision: revision}}
	}
	events := progress(9)
	events.Events = []*clientv3.Event{{}}
	ask := func(context.Context) error { return nil }
	for name, c := range map[string]struct {
		responses []clientv3.WatchResponse
		ok        bool
	}{
		"events only":    {[]clientv3.WatchResponse{events}, false},
		"progress early": {[]clientv3.WatchResponse{progress(4)}, false},
		"progress there": {[]clientv3.WatchResponse{progress(4), progress(5)}, true},
	} {
		responses := make(chan clientv3.WatchResponse, len(c.responses))
		for _, response := range c.responses {
			responses <- response
		}
		close(responses)
		if err := caughtUp(context.Background(), ask, responses, 5); (err == nil) != c.ok {
			t.Errorf("%s: got %v, want ok=%v", name, err, c.ok)
		}
	}
}
