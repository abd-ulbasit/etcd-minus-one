package observe

// What the client does in each row, between the quiet time and the second client:
// docs/milestones/2.md. It is the client's own list and not internal/rows, which is the judge's. The
// judge reads the writes and stops of a file and refuses one that does not have the steps of its
// row, so two lists that differ show as a refused run. rows_test.go holds them against each other.

import (
	"context"
	"errors"
	"net/http/httptrace"
	"sync"
	"time"
)

// plan is one row as the client does it.
type plan struct {
	ghostFirst bool // ghost is there before the steps: the row does not create it
	steps      func(*run, context.Context) error
	listAtOnce bool // a list begins right after the last step, while a change may still be late
	later      int  // the updates of keep after the second client
	stopsEtcd  bool
}

var plans = map[int]plan{
	1: {ghostFirst: true, steps: (*run).deleteGhost, listAtOnce: true, later: 1},
	2: {ghostFirst: true, steps: (*run).updateThenDelete, listAtOnce: true, later: 1},
	3: {steps: (*run).createGhost, listAtOnce: true, later: 1},
	4: {steps: (*run).createGhost, listAtOnce: true, later: 1},
	5: {ghostFirst: true, steps: (*run).twoUpdates, later: 1},
	6: {steps: (*run).createGhost, later: 1},
	7: {steps: (*run).createBetweenStops, later: 20, stopsEtcd: true},
	8: {ghostFirst: true, steps: (*run).pageThenUpdate, later: 1},
	9: {ghostFirst: true, steps: (*run).updateThenGet, later: 1},
}

func (r *run) deleteGhost(ctx context.Context) error { return r.client.Delete(ctx, Ghost) }

func (r *run) createGhost(ctx context.Context) error { return r.client.Create(ctx, Ghost) }

func (r *run) updateThenDelete(ctx context.Context) error {
	if err := r.client.Update(ctx, Ghost); err != nil {
		return err
	}
	return r.deleteGhost(ctx)
}

// twoUpdates is two clients that patch different fields of ghost. The second is sent a gap after
// the first, whether or not the first has come back: in the break and the twin it has not.
func (r *run) twoUpdates(ctx context.Context) error {
	// The marks are given here, so that the first one sent has the first mark.
	mark := r.client.nextMark(Ghost)
	sent, first := make(chan struct{}), make(chan error, 1)
	leaving := sync.OnceFunc(func() { close(sent) })
	// GetConn is called once the request has noted its start, so the gap counts from that time and
	// not from when the goroutine was made: a paused machine cannot shorten it.
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) { leaving() }})
	go func() {
		defer leaving() // a request that fails at once never gets to GetConn
		_, err := r.client.patch(traced, Ghost, mark)
		first <- err
	}()
	<-sent
	select {
	case <-time.After(r.schedule.Gap):
	case <-ctx.Done():
	}
	second := r.client.Update(ctx, Ghost)
	return errors.Join(<-first, second)
}

func (r *run) pageThenUpdate(ctx context.Context) error {
	if err := r.client.PageOne(ctx); err != nil {
		return err
	}
	return r.client.Update(ctx, Ghost)
}

// updateThenGet sends nothing between the answer to the update and the get: the get has to be the
// first read after it. There are no rounds here, and reads of /metrics do not read ghost.
func (r *run) updateThenGet(ctx context.Context) error {
	if err := r.client.Update(ctx, Ghost); err != nil {
		return err
	}
	return r.client.Get(ctx, 0, Ghost)
}
