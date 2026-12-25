package main

import (
	"context"
	"fmt"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

// follower reads the watch of a run and keeps how far it has come.
type follower struct {
	ask       func(context.Context) error // asks for an "up to date" message
	responses clientv3.WatchChan
	change    int64 // the highest revision of a change that arrived
	progress  int64 // the highest revision of an "up to date" message
}

// until reads until the watch has a change at revision change or later, and has been told that it is
// up to date with revision upTo. One without the other is not enough: a message that says "up to
// date" may overtake a held change, and a change alone does not say that no more will come.
func (f *follower) until(ctx context.Context, change, upTo int64) error {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	never := func() error {
		return fmt.Errorf("watch never caught up with revision %d: %w", upTo, ctx.Err())
	}
	for f.change < change || f.progress < upTo {
		select {
		case <-tick.C:
			if err := f.ask(ctx); err != nil {
				return fmt.Errorf("asking for progress: %w", err)
			}
		case response, open := <-f.responses:
			// The client closes the channel when ctx ends, so a closed channel may mean that time is over.
			if !open && ctx.Err() == nil {
				return fmt.Errorf("watch closed without an error before revision %d", upTo)
			}
			if !open {
				return never()
			}
			if err := response.Err(); err != nil {
				return fmt.Errorf("watch ended early: %w", err)
			}
			f.take(response)
		case <-ctx.Done():
			return never()
		}
	}
	return nil
}

func (f *follower) take(response clientv3.WatchResponse) {
	if response.IsProgressNotify() {
		f.progress = max(f.progress, response.Header.Revision)
	}
	for _, event := range response.Events {
		f.change = max(f.change, event.Kv.ModRevision)
	}
}
