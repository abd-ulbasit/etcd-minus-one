package observe

// Row 7: etcd is stopped, its data copied and later put back, by lab/etcd.sh. In a stop the client
// only tries a get and a list until both succeed. A failed request is no answer and is only counted.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// keepsBefore is how often keep is updated between the copy and the create of ghost. These writes
// are what the old copy lacks.
const keepsBefore = 5

// putBacks is the second stop of each variant that has one: the outage line and the argument of
// lab/etcd.sh. The twin copies again after the stop, so it loses nothing.
var putBacks = map[string]struct{ what, verb string }{
	variantBreak: {record.WhatPutBackOld, "put-back old"},
	variantTwin:  {record.WhatPutBackNow, "put-back now"},
}

// createBetweenStops is the steps of row 7. A clean run does the same writes and stops nothing.
func (r *run) createBetweenStops(ctx context.Context) error {
	put, stops := putBacks[r.work.Variant]
	if stops {
		if err := r.outage(ctx, record.WhatCopy, "copy"); err != nil {
			return err
		}
	}
	var version string
	for range keepsBefore {
		var err error
		if version, err = r.client.patch(ctx, Keep, r.client.nextMark(Keep)); err != nil {
			return err
		}
	}
	// The judge wants every earlier write on watch 1 before the create. Waiting for it also shows
	// that the API server watches etcd again, without which the second stop could not be seen.
	if err := r.awaitTold(ctx, r.first, Keep, version); err != nil {
		return err
	}
	if err := r.rounds(ctx, []*watching{r.first}, r.schedule.Quiet, r.schedule.Round); err != nil {
		return err
	}
	if err := r.createGhost(ctx); err != nil {
		return err
	}
	if !stops {
		return nil
	}
	return r.outage(ctx, put.what, put.verb)
}

// outage stops etcd with one call of lab/etcd.sh and writes the line about it, then the get and the
// list that ended it. No round runs meanwhile: the steps and the rounds are one goroutine.
func (r *run) outage(ctx context.Context, what, verb string) error {
	limited, cancel := context.WithTimeout(ctx, r.schedule.OutageLimit)
	defer cancel()
	start := r.client.config.Clock.Now()
	var failed int
	var get, list record.Answer
	err := r.command(limited, r.work.EtcdCommand+" "+verb)
	if err != nil {
		err = fmt.Errorf("etcd command %q: %w", verb, err)
	} else if failed, get, list, err = r.tryUntilBoth(limited); err != nil {
		err = fmt.Errorf("asking after the %s: %w", verb, err)
	}
	if err != nil {
		// The limit counts from the start, so the script's time is part of it.
		if limited.Err() != nil {
			return fmt.Errorf("no get and list succeeded within %s of the %s: %w", r.schedule.OutageLimit, verb, err)
		}
		return err
	}
	add := r.client.config.Observations.Add
	return errors.Join(add(record.Outage{What: what, Start: start, Ready: get.Start, Failed: failed}),
		add(get), add(list))
}

// tryUntilBoth asks for ghost and the list until both succeed, and writes nothing. A success that
// cannot be read ends it: asking again would hide what the server showed behind a number.
func (r *run) tryUntilBoth(ctx context.Context) (failed int, get, list record.Answer, err error) {
	for {
		get, err = r.client.askGet(ctx, 0, Ghost)
		if err == nil {
			list, _, err = r.client.askList(ctx, 0)
		}
		var bad unreadable
		if err == nil || errors.As(err, &bad) {
			return failed, get, list, err
		}
		failed++
		select {
		case <-ctx.Done():
			return failed, get, list, err
		case <-time.After(r.schedule.Retry):
		}
	}
}

// command runs one of the lab scripts.
func (r *run) command(ctx context.Context, command string) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	// A file and not a pipe: a server the command leaves behind would hold a pipe open.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}
