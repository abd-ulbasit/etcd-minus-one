package observe

import (
	"context"
	"fmt"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Schedule says how long each part of run B takes. The tests use a short one.
type Schedule struct {
	Round        time.Duration // between two rounds
	Quiet        time.Duration // from the opening of the first watch to the delete
	Dense        time.Duration // after the delete, rounds stay this close
	Sparse       time.Duration // between two rounds after that
	Wait         time.Duration // from the delete to the restart
	After        time.Duration // of rounds after the restart
	RestartLimit time.Duration // for the restart command
	CloseLimit   time.Duration // for the first watch to end, after the restart command
	Gap          time.Duration // row 5: from one patch to the other
	Retry        time.Duration // row 7: between two tries after etcd was stopped
	OutageLimit  time.Duration // row 7: from the stop until a get and a list succeed
	ToldLimit    time.Duration // row 7: for watch 1 to be told of an update
}

// DefaultSchedule is the run of docs/milestones/1.md, with the given time from delete to restart.
func DefaultSchedule(wait time.Duration) Schedule {
	return Schedule{Round: time.Second, Quiet: 35 * time.Second, Dense: time.Minute, Sparse: 10 * time.Second,
		Wait: wait, After: time.Minute, RestartLimit: 3 * time.Minute, CloseLimit: 30 * time.Second,
		// The 60 seconds of an outage are from the PRD.
		Gap: 500 * time.Millisecond, Retry: 500 * time.Millisecond, OutageLimit: time.Minute, ToldLimit: 30 * time.Second}
}

// phase is a stretch of time with rounds at one distance.
type phase struct {
	until time.Time
	every time.Duration
}

// afterStep says how to read from the row's last step to the restart: close at first, then less
// often.
func (s Schedule) afterStep(stepped time.Time) []phase {
	return []phase{{stepped.Add(min(s.Dense, s.Wait)), s.Round}, {stepped.Add(s.Wait), s.Sparse}}
}

// Run is run B: create, watch, the row's steps, a second client, wait, restart, look again.
//
// Rounds are numbered from 1. What is read outside the rounds, such as the list a watch starts
// from and the gets of the second client, has round 0, so that it does not look like a round with
// something missing.
//
// Any failure ends the run with an error, and then the caller must not end the files. One Client
// runs one Run.
func (c *Client) Run(parent context.Context, s Schedule, w Work) error {
	if err := w.Check(); err != nil {
		return err
	}
	// Whatever fails beside the steps cancels ctx with its reason, which stops the steps.
	ctx, fail := context.WithCancelCause(parent)
	defer fail(nil)
	r := &run{client: c, schedule: s, work: w, plan: plans[w.row()], fail: fail, stopMetrics: func() {}}
	return r.finish(ctx, r.steps(ctx))
}

func (r *run) steps(ctx context.Context) error {
	if err := r.begin(ctx); err != nil {
		return err
	}
	if err := r.plan.steps(r, ctx); err != nil {
		return err
	}
	stepped := time.Now()
	if r.plan.listAtOnce {
		if _, err := r.client.List(ctx, 0); err != nil {
			return err
		}
	}
	second, err := r.secondClient(ctx)
	if err != nil {
		return fmt.Errorf("second client: %w", err)
	}
	// The two watches that the restart has to end.
	watches := []*watching{r.first, second}
	if err := r.wait(ctx, watches, stepped); err != nil {
		return err
	}
	if err := r.restart(ctx, watches); err != nil {
		return err
	}
	return r.lookAgain(ctx)
}

// begin creates the objects that are there before the steps, opens the first watch and stays quiet.
func (r *run) begin(ctx context.Context) error {
	if err := r.startMetrics(ctx); err != nil {
		return err
	}
	if err := r.client.Create(ctx, Keep); err != nil {
		return err
	}
	if r.plan.ghostFirst {
		if err := r.client.Create(ctx, Ghost); err != nil {
			return err
		}
	}
	var err error
	if r.first, err = r.openWatch(ctx, 1); err != nil {
		return err
	}
	return r.rounds(ctx, []*watching{r.first}, r.schedule.Quiet, r.schedule.Round)
}

// secondClient reads once after the row's steps, and watches from what it listed: watch 3. It is
// the same in every row. Its list may be held back as long as a change is, and then what comes
// next waits too.
func (r *run) secondClient(ctx context.Context) (*watching, error) {
	for _, name := range []string{Keep, Ghost} {
		if err := r.client.Get(ctx, 0, name); err != nil {
			return nil, err
		}
	}
	return r.openWatch(ctx, 3)
}

// wait makes the later messages, the last writes, and then only reads until it is time to restart.
func (r *run) wait(ctx context.Context, watches []*watching, stepped time.Time) error {
	for range r.plan.later {
		if err := r.client.Update(ctx, Keep); err != nil {
			return err
		}
	}
	for i, p := range r.schedule.afterStep(stepped) {
		// The first phase reads its round even when the updates left no time for it.
		if left := time.Until(p.until); i == 0 || left > 0 {
			if err := r.rounds(ctx, watches, left, p.every); err != nil {
				return err
			}
		}
	}
	return nil
}

// restart runs the command and writes when it began and when it returned. No request is in flight
// meanwhile, but for the watches, which the restart has to end.
func (r *run) restart(ctx context.Context, watches []*watching) error {
	r.stopMetrics()
	// One last reading: the counters start at 0 again, and what grew since the last one would be lost.
	if err := r.client.scrape(ctx); err != nil {
		return fmt.Errorf("reading /metrics: %w", err)
	}
	if err := stillOpen(watches); err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, r.schedule.RestartLimit)
	defer cancel()
	start := r.client.config.Clock.Now()
	err := r.command(limited, r.work.RestartCommand)
	ready := r.client.config.Clock.Now()
	if err != nil {
		return fmt.Errorf("restart command %q: %w", r.work.RestartCommand, err)
	}
	if err := r.client.config.Observations.Add(record.Restart{Start: start, Ready: ready}); err != nil {
		return err
	}
	return r.awaitClosed(ctx, watches)
}

// awaitClosed waits for the CLOSED line of each watch. A watch that lives on was not cut off by
// any restart.
func (r *run) awaitClosed(ctx context.Context, watches []*watching) error {
	limit := time.After(r.schedule.CloseLimit)
	for _, w := range watches {
		select {
		case <-w.ended:
		case <-limit:
			return fmt.Errorf("watch %d did not end within %s of the restart command: was the API server restarted?",
				w.number, r.schedule.CloseLimit)
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}

// lookAgain reads the new API server with a new watch.
func (r *run) lookAgain(ctx context.Context) error {
	if err := r.startMetrics(ctx); err != nil {
		return err
	}
	watch, err := r.openWatch(ctx, 2)
	if err != nil {
		return err
	}
	return r.rounds(ctx, []*watching{watch}, r.schedule.After, r.schedule.Round)
}
