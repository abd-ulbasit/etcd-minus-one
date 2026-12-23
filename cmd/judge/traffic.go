package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"
)

// The break of the first row hides the delete of ghost. keep is written once more after it, because a
// change that is missing is only proven lost when something later arrives.
const (
	keep  = "/registry/configmaps/default/keep"
	ghost = "/registry/configmaps/default/ghost"
)

// traffic creates, updates, deletes and reads two keys while a second client watches them.
// It returns once the watch has been told that it is up to date with the last write.
func traffic(ctx context.Context, writer, watcher *client.RecordingClient) error {
	// The validators want proof that the store was empty: a read that sees revision 1.
	if _, err := writer.Get(ctx, keep); err != nil {
		return fmt.Errorf("first read: %w", err)
	}
	watchCtx, stop := context.WithCancel(ctx)
	defer stop()
	responses := watcher.Watch(watchCtx, "/registry/", 2, true, true, true)
	last, err := writes(ctx, writer)
	if err != nil {
		return err
	}
	if err := caughtUp(watchCtx, watcher.RequestProgress, responses, last); err != nil {
		return err
	}
	stop()
	for range responses { // the client records until the channel closes
	}
	return nil
}

// writes makes the writes and reads and returns the revision of the last write.
func writes(ctx context.Context, writer *client.RecordingClient) (int64, error) {
	var last int64
	var failed error
	// write runs "if key was last changed at revision mod, then op, else read it" and wants it to be
	// accepted or refused as said. After one failure it does nothing more.
	write := func(key string, mod int64, op clientv3.Op, accepted bool) int64 {
		if failed != nil {
			return 0
		}
		response, err := writer.Txn(ctx).If(clientv3.Compare(clientv3.ModRevision(key), "=", mod)).
			Then(op).Else(clientv3.OpGet(key)).Commit()
		switch {
		case err != nil:
			failed = fmt.Errorf("writing %s: %w", key, err)
			return 0
		case response.Succeeded != accepted:
			failed = fmt.Errorf("writing %s at revision %d: accepted is %v, want %v", key, mod, response.Succeeded, accepted)
		}
		last = response.Header.Revision
		return last
	}
	keepCreated := write(keep, 0, clientv3.OpPut(keep, "v1"), true)
	ghostCreated := write(ghost, 0, clientv3.OpPut(ghost, "v1"), true)
	keepUpdated := write(keep, keepCreated, clientv3.OpPut(keep, "v2"), true)
	write(keep, keepCreated, clientv3.OpPut(keep, "stale"), false) // keep has changed since
	if failed != nil {
		return 0, failed
	}
	if err := reads(ctx, writer, ghostCreated); err != nil {
		return 0, err
	}
	write(ghost, ghostCreated, clientv3.OpDelete(ghost), true)
	write(keep, keepUpdated, clientv3.OpPut(keep, "v3"), true)
	return last, failed
}

// reads reads one key, then all keys now and at the older revision.
func reads(ctx context.Context, writer *client.RecordingClient, older int64) error {
	if _, err := writer.Get(ctx, keep); err != nil {
		return fmt.Errorf("reading %s: %w", keep, err)
	}
	for _, revision := range []int64{0, older} {
		if _, err := writer.Range(ctx, "/registry/", "/registry0", revision, 0, false); err != nil {
			return fmt.Errorf("listing at revision %d: %w", revision, err)
		}
	}
	return nil
}

// caughtUp asks for "you are up to date" messages until one covers revision last.
func caughtUp(ctx context.Context, ask func(context.Context) error, responses clientv3.WatchChan, last int64) error {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := ask(ctx); err != nil {
				return fmt.Errorf("asking for progress: %w", err)
			}
		case response, open := <-responses:
			// The client closes the channel when ctx ends, so a closed channel may mean that time is over.
			if !open && ctx.Err() == nil {
				return fmt.Errorf("watch closed without an error before revision %d", last)
			}
			if !open {
				return neverCaughtUp(ctx, last)
			}
			if err := response.Err(); err != nil {
				return fmt.Errorf("watch ended early: %w", err)
			}
			if response.IsProgressNotify() && response.Header.Revision >= last {
				return nil
			}
		case <-ctx.Done():
			return neverCaughtUp(ctx, last)
		}
	}
}

func neverCaughtUp(ctx context.Context, last int64) error {
	return fmt.Errorf("watch never caught up with revision %d: %w", last, ctx.Err())
}

// checkShape refuses traffic that could not show a hidden delete of ghost. The changes are read from what
// etcd stored, not from the watch: a change that the watch missed is for the checker to name.
func checkShape(reports []report.ClientReport, stored []model.EtcdRequest) error {
	before, deletes, after, last := 0, 0, 0, int64(0)
	replay := model.NewReplay(stored)
	for _, event := range replay.Events {
		switch {
		case event.Key == ghost && event.Type == model.DeleteOperation:
			deletes++
		case deletes == 0:
			before++
		default:
			after++
		}
		last = event.Revision
	}
	switch {
	case deletes != 1:
		return fmt.Errorf("%s was deleted %d times, want once", ghost, deletes)
	case before < 2:
		return fmt.Errorf("%d changes before the delete of %s, want at least 2", before, ghost)
	case after == 0:
		return fmt.Errorf("no write after the delete of %s", ghost)
	}
	if progress := lastProgress(reports); progress < last {
		return fmt.Errorf("the last progress message is at revision %d, want %d or later", progress, last)
	}
	return checkWatches(reports, replay)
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
