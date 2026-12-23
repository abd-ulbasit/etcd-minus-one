package main

import (
	"context"
	"fmt"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"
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
	if err := caughtUp(watchCtx, watcher, responses, last); err != nil {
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
func caughtUp(ctx context.Context, watcher *client.RecordingClient, responses clientv3.WatchChan, last int64) error {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := watcher.RequestProgress(ctx); err != nil {
				return fmt.Errorf("asking for progress: %w", err)
			}
		case response, open := <-responses:
			if !open || response.Err() != nil {
				return fmt.Errorf("watch ended early: %w", response.Err())
			}
			if response.IsProgressNotify() && response.Header.Revision >= last {
				return nil
			}
		case <-ctx.Done():
			return fmt.Errorf("watch never caught up with revision %d: %w", last, ctx.Err())
		}
	}
}
