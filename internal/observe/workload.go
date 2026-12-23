package observe

import (
	"context"
	"fmt"
	"os"
	"os/exec"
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
}

// DefaultSchedule is the run of docs/milestones/1.md, with the given time from delete to restart.
func DefaultSchedule(wait time.Duration) Schedule {
	return Schedule{Round: time.Second, Quiet: 35 * time.Second, Dense: time.Minute, Sparse: 10 * time.Second,
		Wait: wait, After: time.Minute, RestartLimit: 3 * time.Minute, CloseLimit: 30 * time.Second}
}

// phase is a stretch of time with rounds at one distance.
type phase struct {
	until time.Time
	every time.Duration
}

// afterDelete says how to read from the delete to the restart: close at first, then less often.
func (s Schedule) afterDelete(deleted time.Time) []phase {
	return []phase{{deleted.Add(min(s.Dense, s.Wait)), s.Round}, {deleted.Add(s.Wait), s.Sparse}}
}

// Run is run B: create, watch, delete, wait, restart, look again. restartCommand is run by sh and
// must return only when the new API server is ready.
//
// Rounds are numbered from 1. A list outside the rounds, such as the one a watch starts from, has
// round 0, so that it does not look like a round without its gets.
//
// Any failure ends the run with an error, and then the caller must not end the files. One Client
// runs one Run.
func (c *Client) Run(parent context.Context, s Schedule, restartCommand string) error {
	// Whatever fails beside the steps cancels ctx with its reason, which stops the steps.
	ctx, fail := context.WithCancelCause(parent)
	defer fail(nil)
	r := &run{client: c, schedule: s, fail: fail, stopMetrics: func() {}}
	return r.finish(ctx, r.steps(ctx, restartCommand))
}

func (r *run) steps(ctx context.Context, restartCommand string) error {
	watch, err := r.begin(ctx)
	if err != nil {
		return err
	}
	if err := r.deleteAndWait(ctx, watch); err != nil {
		return err
	}
	if err := r.restart(ctx, watch, restartCommand); err != nil {
		return err
	}
	return r.lookAgain(ctx)
}

// begin creates the two objects, opens the first watch and stays quiet.
func (r *run) begin(ctx context.Context) (*watching, error) {
	if err := r.startMetrics(ctx); err != nil {
		return nil, err
	}
	for _, name := range []string{Keep, Ghost} {
		if err := r.client.Create(ctx, name); err != nil {
			return nil, err
		}
	}
	watch, err := r.openWatch(ctx, 1)
	if err != nil {
		return nil, err
	}
	return watch, r.rounds(ctx, watch, r.schedule.Quiet, r.schedule.Round)
}

// deleteAndWait makes the last two writes and then only reads, until it is time to restart.
func (r *run) deleteAndWait(ctx context.Context, watch *watching) error {
	if err := r.client.Delete(ctx, Ghost); err != nil {
		return err
	}
	deleted := time.Now()
	// This list may be held back as long as the change is, so the update does not wait for it.
	listed := make(chan struct{})
	r.background.Go(func() {
		defer close(listed)
		if _, err := r.client.List(ctx, 0); err != nil {
			r.fail(fmt.Errorf("list after the delete: %w", err))
		}
	})
	if err := r.client.Update(ctx, Keep); err != nil {
		return err
	}
	for i, p := range r.schedule.afterDelete(deleted) {
		// The first phase reads its round even when the update left no time for it.
		if left := time.Until(p.until); i == 0 || left > 0 {
			if err := r.rounds(ctx, watch, left, p.every); err != nil {
				return err
			}
		}
	}
	<-listed
	return context.Cause(ctx)
}

// restart runs the command and writes when it began and when it returned. No request is in flight
// meanwhile, but for the watch, which the restart has to end.
func (r *run) restart(ctx context.Context, watch *watching, command string) error {
	r.stopMetrics()
	// One last reading: the counters start at 0 again, and what grew since the last one would be lost.
	if err := r.client.scrape(ctx); err != nil {
		return fmt.Errorf("reading /metrics: %w", err)
	}
	if watch.hasEnded() {
		return watch.early()
	}
	limited, cancel := context.WithTimeout(ctx, r.schedule.RestartLimit)
	defer cancel()
	cmd := exec.CommandContext(limited, "sh", "-c", command)
	// A file and not a pipe: a server the command leaves behind would hold a pipe open.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	start := r.client.config.Clock.Now()
	err := cmd.Run()
	ready := r.client.config.Clock.Now()
	if err != nil {
		return fmt.Errorf("restart command %q: %w", command, err)
	}
	if err := r.client.config.Observations.Add(record.Restart{Start: start, Ready: ready}); err != nil {
		return err
	}
	// Its CLOSED line must be in the file. A watch that lives on was not cut off by any restart.
	select {
	case <-watch.ended:
		return nil
	case <-time.After(r.schedule.CloseLimit):
		return fmt.Errorf("watch 1 did not end within %s of the restart command: was the API server restarted?",
			r.schedule.CloseLimit)
	case <-ctx.Done():
		return context.Cause(ctx)
	}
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
	if err := r.rounds(ctx, watch, r.schedule.After, r.schedule.Round); err != nil {
		return err
	}
	if watch.hasEnded() {
		return watch.early()
	}
	return nil
}
