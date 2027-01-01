package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runshape"
)

// The keys and values are those that the rules of internal/runshape look for.
const (
	keep      = runshape.Keep
	ghost     = runshape.Ghost
	lastValue = runshape.LastValue
)

// story is one run of the traffic. After the first failure its steps do nothing more, so that the
// steps of a row read one under the other and the first error is the one reported.
type story struct {
	ctx      context.Context
	row      rows.Row
	part     func(*story) // what the row does in the middle of the frame
	key      string       // of a cluster row: what its part writes
	marker   string       // of a cluster row that waits for one: GO
	writer   *client.RecordingClient
	second   *client.RecordingClient // writes in row 5 only
	watch    *follower
	outages  []string // the steps of lab/etcd.sh that this run takes
	taken    int      // how many of them it has taken
	stopEtcd func(ctx context.Context, what string) error
	mod      map[string]int64 // the revision at which each key was last written, as far as we know
	last     int64            // of the latest write that etcd accepted
	err      error
}

// traffic is the frame that every row has: a first read of the empty store, a few writes, reads now
// and at an older revision, the row's part, a last write, and then the watch until it has that write.
func (s *story) traffic(watcher *client.RecordingClient) error {
	// The validators want proof that the store was empty: a read that sees revision 1.
	if _, err := s.writer.Get(s.ctx, keep); err != nil {
		return fmt.Errorf("first read: %w", err)
	}
	watchCtx, stop := context.WithCancel(s.ctx)
	defer stop()
	s.watch = &follower{ask: watcher.RequestProgress,
		responses: watcher.Watch(watchCtx, "/registry/", 1, true, true, true)}
	// A progress message says that etcd has the watch. It sends none for a watch from a revision that
	// is still to come, so the watch starts at 1. Before etcd has it, etcd could put several changes
	// into one message, and a swap of minus would then move others too.
	s.err = s.watch.until(watchCtx, 0, 1)
	s.begin()
	s.part(s)
	s.put(keep, lastValue)
	s.seen()
	// A twin that never stops etcd would look like any good run.
	if s.err == nil && s.taken != len(s.outages) {
		s.err = fmt.Errorf("%d of the steps %q of lab/etcd.sh were taken", s.taken, s.outages)
	}
	if s.err != nil {
		return s.err
	}
	stop()
	for range s.watch.responses { // the client records until the channel closes
	}
	return nil
}

// begin makes the writes and reads before the row's part. ghost is there from the start in the rows
// that do not create it themselves.
func (s *story) begin() {
	created := s.put(keep, "v1")
	older := created
	if !slices.Contains(s.row.Steps, rows.Create) {
		older = s.put(ghost, "v1")
	}
	s.put(keep, "v2")
	s.refused(keep, created, "stale") // keep has changed since
	s.get(keep)
	s.list("/registry/", "/registry0", 0)
	s.list("/registry/", "/registry0", older)
}

// seen waits until the watch has every change that was written, and a progress message that says
// so. A change that minus hides is never the last one: the watch gets the ones written after it.
func (s *story) seen() {
	if s.err == nil {
		s.err = s.watch.until(s.ctx, s.last, s.last)
	}
}

// commit runs "if key was last changed at revision mod, then op, else read it".
func commit(ctx context.Context, c *client.RecordingClient, key string, mod int64, op clientv3.Op) (
	*clientv3.TxnResponse, error,
) {
	response, err := c.Txn(ctx).If(clientv3.Compare(clientv3.ModRevision(key), "=", mod)).
		Then(op).Else(clientv3.OpGet(key)).Commit()
	if err != nil {
		return nil, fmt.Errorf("writing %s at revision %d: %w", key, mod, err)
	}
	return response, nil
}

// write is a write that etcd must accept, or refuse, as said. It returns the revision of etcd.
func (s *story) write(key string, mod int64, op clientv3.Op, accepted bool) int64 {
	if s.err != nil {
		return 0
	}
	response, err := commit(s.ctx, s.writer, key, mod, op)
	switch {
	case err != nil:
		s.err = err
		return 0
	case response.Succeeded != accepted:
		s.err = fmt.Errorf("writing %s at revision %d: accepted is %v, want %v", key, mod, response.Succeeded, accepted)
	case accepted:
		s.mod[key], s.last = response.Header.Revision, response.Header.Revision
	}
	return response.Header.Revision
}

func (s *story) put(key, value string) int64 {
	return s.write(key, s.mod[key], clientv3.OpPut(key, value), true)
}

func (s *story) refused(key string, mod int64, value string) {
	s.write(key, mod, clientv3.OpPut(key, value), false)
}

func (s *story) remove(key string) { s.write(key, s.mod[key], clientv3.OpDelete(key), true) }

func (s *story) get(key string) {
	if s.err != nil {
		return
	}
	if _, err := s.writer.Get(s.ctx, key); err != nil {
		s.err = fmt.Errorf("reading %s: %w", key, err)
	}
}

// list reads a range at a revision, 0 for the newest, and returns the revision etcd was at. A list
// that etcd refuses because that revision is gone is an answer too: row 8 wants one.
func (s *story) list(start, end string, revision int64) int64 {
	if s.err != nil {
		return 0
	}
	response, err := s.writer.Range(s.ctx, start, end, revision, 0, false)
	switch {
	case revision != 0 && errors.Is(err, rpctypes.ErrCompacted):
		return 0
	case err != nil:
		s.err = fmt.Errorf("listing %s at revision %d: %w", start, revision, err)
		return 0
	}
	return response.Header.Revision
}
