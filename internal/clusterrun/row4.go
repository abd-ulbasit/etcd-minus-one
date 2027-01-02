package clusterrun

// The steps of row 4: ghost, and at once a Pod that mounts it. And what other rows use too: the
// waiting for quiet before their steps, and the healing after them.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	reader = "reader" // the Pod of row 4
	// endName is the ConfigMap that is created after the last round.
	endName = "end"

	every = 5 * time.Second // from the start of one round to that of the next
	// burst is how long after the last request of the row the rounds follow each other without a pause. A list
	// makes the API server ask etcd how far its watch is, and that answer is the later message
	// that has to wait behind the held one.
	burst = 3 * time.Second
	// rowQuiet is how long nothing may change before the row begins, and quietLimit how long we
	// wait for that.
	rowQuiet   = 10 * time.Second
	quietLimit = 3 * time.Minute
	// programsLimit is how long after the end of a step we go on waiting for a round that read the
	// programs, before a stop of ours.
	programsLimit = time.Minute
)

// Lengths are how long each step of healing lasts. The first counts from where the judge counts it
// (package clusterverdict): from the answer to the last request or the end of the last stop of etcd,
// whichever is later. The others count from the moment the restarted program is ready again.
type Lengths struct{ First, AfterAPIServer, AfterKubelet time.Duration }

// Full are the lengths of a run that counts. The judge asks for 20, 5 and 5 minutes. The first step
// is 22, because an alert about a stuck rollout can fire as late as 20.5 minutes.
var Full = Lengths{22 * time.Minute, 5 * time.Minute, 5 * time.Minute}

// Run does the steps of the row, the healing and the last write.
func (c *Client) Run(ctx context.Context, l Lengths) error {
	last, err := c.steps(ctx)
	if err != nil {
		return err
	}
	if err := c.heal(ctx, last.End, l); err != nil {
		return err
	}
	// The last write, in no round: it shows that both logs go on to the end.
	_, err = c.create(ctx, record.ResourceConfigMaps, endName, "")
	return err
}

// row4 gives the last request of the row.
func (c *Client) row4(ctx context.Context) (record.Request, error) {
	var none record.Request
	if _, err := c.create(ctx, record.ResourcePods, keep, ""); err != nil {
		return none, err
	}
	if err := c.waitQuiet(ctx, keep); err != nil {
		return none, err
	}
	// Nothing between the two creates: the change is held for 2 seconds.
	if _, err := c.create(ctx, c.config.Row.Object.Resource, c.config.Row.Object.Name, ""); err != nil {
		return none, err
	}
	return c.create(ctx, record.ResourcePods, reader, c.config.Row.Object.Name)
}

// countFrom is when the first step of healing begins to count, for the judge and so for us. last is
// when our last request was answered. Row 7 puts its copy back after that.
func (c *Client) countFrom(last int64) int64 {
	for _, s := range c.stops {
		last = max(last, s.end)
	}
	return last
}

// heal does the three steps of healing. last is when our last request was answered. The rounds
// without a pause count from there and not from a stop: they are about an answer that is held.
func (c *Client) heal(ctx context.Context, last int64, l Lengths) error {
	for c.config.Now() < last+burst.Microseconds() {
		if _, err := c.round(ctx); err != nil {
			return err
		}
	}
	if err := c.roundsBeforeStop(ctx, c.countFrom(last)+l.First.Microseconds()); err != nil {
		return err
	}
	if err := c.readAlerts(ctx); err != nil {
		return err
	}
	old, ready, err := c.restartAPIServer(ctx)
	if err != nil {
		return err
	}
	if err := c.roundsBeforeStop(ctx, ready+l.AfterAPIServer.Microseconds()); err != nil {
		return err
	}
	if err := c.readAlerts(ctx); err != nil {
		return err
	}
	// Before the kubelet is restarted, while it keeps both containers.
	if err := c.saveLogs(ctx, old); err != nil {
		return err
	}
	if ready, err = c.restartKubelet(ctx); err != nil {
		return err
	}
	if err := c.roundsUntil(ctx, ready+l.AfterKubelet.Microseconds()); err != nil {
		return err
	}
	return c.readAlerts(ctx)
}

// rounds makes a round every 5 seconds until done says so. /metrics is read between two of them.
func (c *Client) rounds(ctx context.Context, done func(record.Round) bool) error {
	for {
		r, err := c.round(ctx)
		if err != nil {
			return err
		}
		if done(r) {
			return nil
		}
		c.scrapeIfDue(ctx)
		if err := c.config.Sleep(ctx, every-time.Duration(c.config.Now()-r.Start)*time.Microsecond); err != nil {
			return err
		}
	}
}

// roundsUntil makes rounds, the last of which begins at end or later.
func (c *Client) roundsUntil(ctx context.Context, end int64) error {
	return c.rounds(ctx, func(r record.Round) bool { return r.Start >= end })
}

// roundsBeforeStop is roundsUntil for a step that ends in a stop of ours. The last round before
// any stop has to have read the programs: it says what ran before, and without it a new start
// afterwards shows nothing. So it goes on until a round has.
func (c *Client) roundsBeforeStop(ctx context.Context, end int64) error {
	read := false
	err := c.rounds(ctx, func(r record.Round) bool {
		read = r.Programs.OK
		return r.Start >= end && (read || r.Start >= end+programsLimit.Microseconds())
	})
	if err == nil && !read {
		err = fmt.Errorf("no round read the programs in the %s before a stop of ours", programsLimit)
	}
	return err
}

// waitQuiet makes rounds until the Pods run, are Ready, and what the lists show has not changed for
// 10 seconds.
func (c *Client) waitQuiet(ctx context.Context, pods ...string) error {
	_, err := c.waitUntilQuiet(ctx, rowQuiet, strings.Join(pods, " and "), allRun(pods))
	return err
}

// allRun says of a round whether it shows that all of these Pods run and are Ready.
func allRun(pods []string) func(record.Round) bool {
	return func(r record.Round) bool {
		return !slices.ContainsFunc(pods, func(pod string) bool { return !runs(r, pod) })
	}
}

// waitUntilQuiet is waitQuiet for another length of quiet, or for Pods whose names we do not know:
// ready says whether a round shows them, and who names them in the error. It gives the end of the
// last round that showed a change: what changed was written before that.
func (c *Client) waitUntilQuiet(ctx context.Context, quietFor time.Duration, who string,
	ready func(record.Round) bool) (int64, error) {
	began := c.config.Now()
	var since, changed int64
	var before string
	gaveUp := false
	err := c.rounds(ctx, func(r record.Round) bool {
		shown := view(r.Before)
		stopped := !ready(r)
		if shown != view(r.After) || shown != before || stopped {
			since, changed = r.Start, r.End
		}
		before = view(r.After)
		gaveUp = r.Start > began+quietLimit.Microseconds()
		return gaveUp || r.Start-since >= quietFor.Microseconds()
	})
	if err == nil && gaveUp {
		err = fmt.Errorf("waiting for %s: not all run and are Ready, or something in default keeps changing",
			who)
	}
	return changed, err
}

// view is what two lists showed, as text to compare. A failed list compares equal to none.
func view(l record.Lists) string {
	if !l.Pods.OK || !l.Objects.OK {
		return fmt.Sprintf("failed at %d", l.Pods.Start)
	}
	var all []string
	for _, p := range l.Pods.Items {
		all = append(all, "pod "+p.Name+" "+p.UID+" "+p.Version)
	}
	for _, o := range l.Objects.Items {
		all = append(all, "object "+o.Name+" "+o.UID+" "+o.Version)
	}
	return strings.Join(all, "\n")
}

// runs says whether the node has a running container of this Pod and the list shows it running and
// Ready. The judge does not ask for Ready. We do, before a row: the write that makes a Pod Ready is
// an update of that Pod, and after GO minus would take it for the one it is to change.
func runs(r record.Round, pod string) bool {
	onNode := slices.ContainsFunc(r.Node.Items, func(p record.NodePod) bool {
		return p.Name == pod && slices.ContainsFunc(p.Containers, func(c record.Container) bool {
			return c.State == record.StateRunning
		})
	})
	return onNode && slices.ContainsFunc(r.After.Pods.Items, func(p record.Pod) bool {
		return p.Name == pod && p.Phase == record.PhaseRunning && p.Ready
	})
}
