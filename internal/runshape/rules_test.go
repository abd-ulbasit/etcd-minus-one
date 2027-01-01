package runshape

import (
	"slices"
	"strings"
	"testing"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// These tests hand a rule, or one of its parts, less than a whole run: where a whole run cannot put
// a request, such as first of all.

func viewOf(t *tale, requests []request) view {
	return view{variant: t.variant, requests: requests, changes: model.NewReplay(t.stored).Events, stored: t.stored}
}

// whole is the view of the run of a row, as Check builds it.
func whole(row int, variant fired.Variant) view {
	reports, stored := tell(row, variant, "")
	return view{variant: variant, requests: requestsOf(reports), changes: model.NewReplay(stored).Events, stored: stored}
}

func TestRulesFindWhatTheyLookForInTheFirstRequest(t *testing.T) {
	short := newTale(fired.Twin, "")
	short.put(Ghost, "v1")
	short.get(Ghost)
	if err := createdThenRead(viewOf(short, requestsOf(short.reports()))); err != nil {
		t.Errorf("the create first: %v", err)
	}
	updated := newTale(fired.Twin, "")
	updated.put(Ghost, "v1")
	updated.put(Ghost, "v2")
	updated.get(Ghost)
	updated.get(Ghost)
	after := requestsOf(updated.reports())[1:]
	if err := updatedThenReadTwice(viewOf(updated, after)); err != nil {
		t.Errorf("the update first: %v", err)
	}
	// With fewer than two requests after the update there is nothing to read, and no panic.
	for _, requests := range [][]request{after[:1], after[:2]} {
		if err := updatedThenReadTwice(viewOf(updated, requests)); err == nil {
			t.Errorf("%d requests: accepted", len(requests))
		}
	}
	list := whole(8, fired.Twin)
	first := slices.IndexFunc(list.requests, func(r request) bool {
		return r.in.Type == model.Range && r.in.Range.Start == "/registry/configmaps/"
	})
	list.requests = list.requests[first:]
	if err := oldListAfterCompaction(list); err != nil {
		t.Errorf("the list first: %v", err)
	}
	restore := whole(7, fired.Twin)
	created := slices.IndexFunc(restore.requests, func(r request) bool { return r.wrote(Ghost) })
	restore.requests = restore.requests[created:]
	err := restored(restore, Ghost)
	if want := "0 of the 5 updates of " + Keep + " between the copy and the create of " + Ghost; err == nil ||
		err.Error() != want {
		t.Errorf("the create of row 7 first: got %v", err)
	}
}

func TestTwoChangesBeforeTheDeleteAreEnough(t *testing.T) {
	short := newTale(fired.Twin, "")
	short.put(Keep, "v1")
	short.put(Ghost, "v1")
	short.remove(Ghost)
	if err := deletedOnce(viewOf(short, nil)); err != nil {
		t.Error(err)
	}
}

// A list may be sent before a write and answered after it. Such a write is not "after the list".
func TestAWriteThatTheFirstListShowsDoesNotCount(t *testing.T) {
	const prefix, end = "/registry/configmaps/", "/registry/configmaps0"
	made := newTale(fired.Twin, "")
	made.put(Ghost, "v1")
	made.put(Ghost, "v2")
	old := made.revision
	made.list(prefix, end, 0, nil)
	made.compact(old + 1)
	made.list(prefix, end, old, rpctypes.ErrCompacted)
	h := viewOf(made, requestsOf(made.reports()))
	h.requests[1], h.requests[2] = h.requests[2], h.requests[1] // the list was sent before the update
	err := oldListAfterCompaction(h)
	if err == nil || !strings.Contains(err.Error(), "was written after the list") {
		t.Errorf("got %v", err)
	}
}

// A read counts only if it was sent after the write came back, not at that very moment. A history of
// etcd's cannot hold two such requests of one client, so the time is set here.
func TestAReadSentAsTheWriteCameBackDoesNotCount(t *testing.T) {
	for _, c := range []struct {
		row  int
		rule func(view) error
		from int64 // of the write: 0 for the create of row 6
		want string
	}{
		{6, createdThenRead, 0, "no read of " + Ghost + " after its create came back"},
		{9, updatedThenReadTwice, 1, "the two requests after the update are not two reads of " + Ghost},
	} {
		h := whole(c.row, fired.Twin)
		written := slices.IndexFunc(h.requests, func(r request) bool {
			return r.wrote(Ghost) && min(r.from(), 1) == c.from
		})
		h.requests[written+1].call = h.requests[written].ret
		if err := c.rule(h); err == nil || err.Error() != c.want {
			t.Errorf("row %d: got %v", c.row, err)
		}
	}
}

// A request that is not a transaction asks for no put and names no revision.
func TestARequestThatIsNoTransaction(t *testing.T) {
	get := request{in: model.EtcdRequest{Type: model.Range}}
	always := request{in: model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{}}}
	for _, r := range []request{get, always} {
		if _, put := r.putOf(Ghost); put || r.from() != 0 {
			t.Errorf("%+v: a put %v, from %d", r.in, put, r.from())
		}
	}
	if err := checkLastWrite(nil); err == nil {
		t.Error("an empty log was accepted")
	}
}
