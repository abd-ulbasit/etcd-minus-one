package observe

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// run is one Run: what it reads beside its steps, so that all of it can be stopped.
type run struct {
	client      *Client
	schedule    Schedule
	work        Work
	plan        plan
	first       *watching // watch 1
	fail        context.CancelCauseFunc
	background  sync.WaitGroup
	round       int // the number of the last round
	stopMetrics func()
	stopWatches []context.CancelFunc
}

// finish ends what still runs and waits, so that nothing is written after Run returns. Then it
// says how the run went. A failure beside the steps counts even when it came after the last of
// them: the caller would otherwise end files with a hole.
func (r *run) finish(ctx context.Context, err error) error {
	r.stopMetrics()
	for _, stop := range r.stopWatches {
		stop()
	}
	r.background.Wait()
	// The request that was cut off by such a failure is not the reason.
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

// startMetrics reads /metrics once before it returns, so that there is a reading before whatever
// comes next, and then goes on reading beside the steps until stopMetrics.
func (r *run) startMetrics(ctx context.Context) error {
	if err := r.client.scrape(ctx); err != nil {
		return fmt.Errorf("reading /metrics: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := r.client.Metrics(ctx); err != nil {
			r.fail(err)
		}
	}()
	r.stopMetrics = func() {
		cancel()
		<-done
	}
	return nil
}

type watching struct {
	number int
	ended  chan struct{} // closed once the CLOSED line is written
}

// stillOpen is an error once one of the watches has ended, which nothing but a restart should
// make it do.
func stillOpen(watches []*watching) error {
	for _, w := range watches {
		select {
		case <-w.ended:
			return fmt.Errorf("watch %d ended before its time", w.number)
		default:
		}
	}
	return nil
}

// openWatch lists, and opens a watch from that list.
func (r *run) openWatch(ctx context.Context, number int) (*watching, error) {
	from, err := r.client.List(ctx, 0)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	r.stopWatches = append(r.stopWatches, cancel)
	done, err := r.client.Watch(ctx, number, from)
	if err != nil {
		return nil, err
	}
	w := &watching{number: number, ended: make(chan struct{})}
	r.background.Go(func() {
		defer close(w.ended)
		if err := <-done; err != nil {
			r.fail(err)
		}
	})
	return w, nil
}

// rounds reads a round now and then every so often, for this long. It reads at least one. The
// watches, one or two, must still be open at the end.
func (r *run) rounds(ctx context.Context, watches []*watching, length, every time.Duration) error {
	// A nil channel never fires, so with one watch the second case waits for nothing.
	var ended [2]<-chan struct{}
	for i, w := range watches {
		ended[i] = w.ended
	}
	deadline := time.Now().Add(length)
	over := time.After(length)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		r.round++
		if err := r.client.Round(ctx, r.round); err != nil {
			return err
		}
		select {
		case <-tick.C:
			if time.Now().Before(deadline) {
				continue
			}
		case <-over:
		case <-ended[0]:
		case <-ended[1]:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
		// One exit: an ended watch and the end of the time can be ready together.
		return stillOpen(watches)
	}
}
