package clusterrun

// alerts.jsonl: when Prometheus is asked, and what is written of it. The time that is read goes from
// one question to the next without a hole. If it were wrong, an alert could fire in a time that
// nobody asked about.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// settle is how long before the moment of asking the time that is read ends. A sample with an
	// earlier time may still be on its way into Prometheus.
	settle = 5 * time.Second
	// ruleLimit is how long we wait for keep and our rule: a scrape and an evaluation, and room.
	ruleLimit = 3 * time.Minute
)

// startAlerts is called when keep is there, before the quiet that the row begins with, and begins
// the time that is read. internal/noticed wants our rule firing from the first request of the row
// on, and that takes a scrape of keep and then an evaluation. Without both the run ends here: it
// could say nothing about alerts.
// The wait is made of rounds: the judge refuses a run with 30 seconds without one.
func (c *Client) startAlerts(ctx context.Context) error {
	began := c.config.Now()
	var missing []string
	err := c.rounds(ctx, func(record.Round) bool {
		missing = c.missing(ctx)
		return len(missing) == 0 || c.config.Now()-began >= ruleLimit.Microseconds()
	})
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("waiting for Prometheus: after %s: %s", ruleLimit, strings.Join(missing, "; "))
	}
	var a answers // if the counters cannot be read now, the first time has no data
	now := c.askCounts(ctx, &a)
	c.counted = [2]*counts{now, now}
	c.askedTo = c.config.Now()
	return ctx.Err()
}

// missing says what Prometheus does not have yet of what the row waits for.
func (c *Client) missing(ctx context.Context) []string {
	var missing []string
	for _, wanted := range []struct{ query, without string }{
		{keepSeries, "no sample of keep"},
		{ruleFires, "our rule does not fire"},
	} {
		there, err := c.askNow(ctx, wanted.query)
		switch {
		case err != nil:
			missing = append(missing, observe.ErrorText(err))
		case !there:
			missing = append(missing, wanted.without)
		}
	}
	return missing
}

// readAlerts writes the readings of the time since the last question, and one line about them. A
// question that fails is in the readings as no data and does not end the run. The error is only that
// of the file or of ctx.
func (c *Client) readAlerts(ctx context.Context) error {
	if c.askedTo == 0 {
		// From 1970 on there are millions of readings.
		return errors.New("reading the alerts: the row never waited for Prometheus")
	}
	w := window{from: c.askedTo, to: c.config.Now() - settle.Microseconds(), want: c.config.Rules, stops: c.stops}
	if w.to <= w.from {
		return ctx.Err()
	}
	a := c.askPrometheus(ctx, w)
	// The last numbers were read after the end of the time before, so they may count what failed at the
	// start of this one. Those before them were not: what has changed since then takes the data.
	a.before = c.counted[1]
	c.counted[1] = c.counted[0]
	if a.now != nil {
		c.counted[0] = a.now
	}
	all, why := readings(a, w)
	without := 0
	for _, r := range all {
		if err := c.config.Alerts.Add(r); err != nil {
			return err
		}
		if !r.Data {
			without++
		}
	}
	c.askedTo = w.to
	said := "all with data"
	if without > 0 {
		said = fmt.Sprintf("%d without data: %s", without, strings.Join(why, "; "))
	}
	fmt.Fprintf(c.config.Say, "alerts: %d readings, %s\n", len(all), said)
	return ctx.Err()
}
