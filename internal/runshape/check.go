// Package runshape says whether the traffic of run A came out as its row needs, from what the clients
// recorded and what etcd stored. It exists because a checker that passes says nothing if the situation
// of the row never happened. If it were wrong, a run that could not show its break would count.
package runshape

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// The traffic and the rules share these. Keep is written once more after the row's part, because a
// change that is missing is only proven lost when something later arrives.
const (
	Keep      = "/registry/configmaps/default/keep"
	Ghost     = "/registry/configmaps/default/ghost"
	LastValue = "v3" // what the last write of Keep puts
	// Apart is the least time between the two updates of row 5.
	Apart = 500 * time.Millisecond
)

// view is what a rule of a row looks at.
type view struct {
	variant  fired.Variant
	requests []request              // of all clients, in the order they were sent
	changes  []model.PersistedEvent // what etcd stored
	stored   []model.EtcdRequest
}

// request is one request of a client, as it recorded it.
type request struct {
	client    int
	call, ret int64
	in        model.EtcdRequest
	out       model.MaybeEtcdResponse
}

func requestsOf(reports []report.ClientReport) []request {
	var all []request
	for _, r := range reports {
		for _, operation := range r.KeyValue {
			// A request of another type would be refused by storejudge. Here it reads as no request.
			in, _ := operation.Input.(model.EtcdRequest)
			out, _ := operation.Output.(model.MaybeEtcdResponse)
			all = append(all, request{r.ClientID, operation.Call, operation.Return, in, out})
		}
	}
	slices.SortStableFunc(all, func(a, b request) int { return cmp.Compare(a.call, b.call) })
	return all
}

// putOf is the put that the request asks of the key, if it asks for one.
func (r request) putOf(key string) (model.PutOptions, bool) {
	if r.in.Txn != nil {
		for _, op := range r.in.Txn.OperationsOnSuccess {
			if op.Type == model.PutOperation && op.Put.Key == key {
				return op.Put, true
			}
		}
	}
	return model.PutOptions{}, false
}

// from is the revision that the condition of a write names, 0 for a create.
func (r request) from() int64 {
	if r.in.Txn == nil || len(r.in.Txn.Conditions) == 0 {
		return 0
	}
	return r.in.Txn.Conditions[0].ExpectedRevision
}

// wrote says that the request is a put of the key that etcd accepted and the client was told.
func (r request) wrote(key string) bool {
	_, put := r.putOf(key)
	return put && r.out.Error == "" && r.out.Txn != nil && !r.out.Txn.Failure
}

// got says that the request is an answered get of the newest of the key.
func (r request) got(key string) bool {
	return r.in.Type == model.Range && r.in.Range.Start == key && r.in.Range.End == "" &&
		r.in.Range.Revision == 0 && r.out.Error == ""
}

func (h view) changesOf(key string) []model.PersistedEvent {
	var of []model.PersistedEvent
	for _, event := range h.changes {
		if event.Key == key {
			of = append(of, event)
		}
	}
	return of
}

// Check refuses traffic that could not show the break of its row. The changes are read from
// what etcd stored, not from the watch: a change that the watch missed is for the checker to name.
func Check(row int, variant fired.Variant, reports []report.ClientReport, stored []model.EtcdRequest) error {
	rule, known := shapes[row]
	if !known {
		return fmt.Errorf("row %d has no rule for its traffic", row)
	}
	return check(fmt.Sprintf("row %d", row), rule, variant, reports, stored)
}

// check is what every row shares, around the rule of its own part.
func check(name string, rule func(view) error, variant fired.Variant, reports []report.ClientReport,
	stored []model.EtcdRequest,
) error {
	replay := model.NewReplay(stored)
	h := view{variant: variant, requests: requestsOf(reports), changes: replay.Events, stored: stored}
	if err := rule(h); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err := checkLastWrite(stored); err != nil {
		return err
	}
	last := int64(0)
	for _, event := range replay.Events { // etcd's log has them in the order of their revisions
		last = event.Revision
	}
	if progress := lastProgress(reports); progress < last {
		return fmt.Errorf("the last progress message is at revision %d, want %d or later", progress, last)
	}
	return checkWatches(reports, replay)
}

// checkLastWrite wants the frame's last write to be the last thing etcd stored: something that is
// written after the row's part.
func checkLastWrite(stored []model.EtcdRequest) error {
	if len(stored) > 0 {
		last := request{in: stored[len(stored)-1]}
		if put, ok := last.putOf(Keep); ok && put.Value == model.ToValueOrHash(LastValue) {
			return nil
		}
	}
	return fmt.Errorf("no write after the row's part: the last request etcd stored is not the last put of %s", Keep)
}

// checkWatches refuses a watch that would give etcd's watch checks less to look at than there is: without
// previous values PrevKV is skipped, and a change the watch never asked for cannot be found missing.
func checkWatches(reports []report.ClientReport, replay *model.EtcdReplay) error {
	for _, r := range reports {
		for _, watch := range r.Watch {
			asked := watch.Request
			switch {
			case !asked.WithPrevKV:
				return errors.New("the watch does not ask for previous values")
			case asked.Revision == 0: // "from now" may be after the first changes
				return errors.New("the watch starts at no fixed revision")
			case len(replay.EventsForWatch(asked)) != len(replay.Events):
				return fmt.Errorf("the watch of %q from revision %d does not cover every change", asked.Key, asked.Revision)
			}
		}
	}
	return nil
}

// lastProgress is the highest revision a progress message named, or 0 without one.
func lastProgress(reports []report.ClientReport) int64 {
	revision := int64(0)
	for _, r := range reports {
		for _, watch := range r.Watch {
			for _, response := range watch.Responses {
				if response.IsProgressNotify {
					revision = max(revision, response.Revision)
				}
			}
		}
	}
	return revision
}
