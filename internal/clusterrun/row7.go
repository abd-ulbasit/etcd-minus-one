package clusterrun

// The steps of row 7: etcd is stopped, its folder copied, some writes are made, and the older copy
// is put back. In the twin a copy made just then is put back, and a clean run stops nothing.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The variants of a run, as Config.Variant says them. Rows 1, 4 and 5 take the same steps in all.
const (
	Break = "break"
	Twin  = "twin"
	Clean = "clean"
)

const (
	ghost = "ghost" // the Pod of row 7
	// updates of the object of the row put the revision of ghost well above that of the copy.
	updates = 5
	// writeGap is how long nobody writes in default before a stop (issue 127). The rows before use
	// twice that before they begin: here every second counts towards youngest.
	writeGap = 5 * time.Second
	// ghostLimit is how long ghost has to be Ready, and backLimit how long after etcd.sh a get and
	// a list have to succeed.
	ghostLimit = time.Minute
	backLimit  = time.Minute
	// etcdLimit is for one call of etcd.sh, which itself waits 60 seconds for etcd to end.
	etcdLimit = 3 * time.Minute
	// youngest is how old the API server may at most be when the older copy is back. Every 5
	// minutes it cleans up old history and keeps a key for that, which the copy must not lack. The
	// key comes 300 seconds after the start of its container or later, so this leaves 15.
	youngest = 4*time.Minute + 45*time.Second
)

// row7 gives the last request of the row, the create of ghost.
func (c *Client) row7(ctx context.Context) (record.Request, error) {
	var none record.Request
	object := c.config.Row.Object
	if _, err := c.create(ctx, record.ResourcePods, keep, ""); err != nil {
		return none, err
	}
	if _, err := c.create(ctx, object.Resource, object.Name, ""); err != nil {
		return none, err
	}
	if err := c.waitBeforeStop(ctx, keep); err != nil {
		return none, err
	}
	stops := c.config.Variant != Clean
	if stops {
		if err := c.stopEtcd(ctx, record.WhatCopy, "copy"); err != nil {
			return none, err
		}
	}
	for range updates {
		if _, err := c.update(ctx, object.Resource, object.Name); err != nil {
			return none, err
		}
	}
	last, err := c.create(ctx, record.ResourcePods, ghost, "")
	if err != nil {
		return none, err
	}
	if err := c.waitForGhost(ctx); err != nil {
		return none, err
	}
	if !stops {
		return last, nil
	}
	// The last writes were not ours: the kubelet's, which made ghost Ready, and any after those.
	if err := c.waitBeforeStop(ctx, keep, ghost); err != nil {
		return none, err
	}
	return last, c.putBack(ctx)
}

// waitBeforeStop makes rounds until the Pods run and nothing has changed, whoever wrote, in what we
// look at: the Pods and, of the ConfigMaps, count, the objects that this row writes. Then it waits
// until writeGap has passed since anything that changed can have been written, so that no write
// overlaps the stop.
func (c *Client) waitBeforeStop(ctx context.Context, pods ...string) error {
	changed, err := c.waitUntilQuiet(ctx, writeGap, strings.Join(pods, " and "), allRun(pods))
	if err != nil {
		return err
	}
	return c.config.Sleep(ctx, writeGap-time.Duration(c.config.Now()-changed)*time.Microsecond)
}

// past says whether more than the limit lies between began and now, both in microseconds.
func past(now, began int64, limit time.Duration) bool { return now > began+limit.Microseconds() }

// tooOld says whether the API server was too old when the older copy was back.
func tooOld(age time.Duration) bool { return age >= youngest }

// waitForGhost makes rounds until one shows ghost on the node and Ready in its get, and then one
// more. Without rounds the wait would be a gap.
func (c *Client) waitForGhost(ctx context.Context) error {
	began := c.config.Now()
	shown := false
	err := c.rounds(ctx, func(r record.Round) bool {
		shown = readyOnNode(r, ghost)
		return shown || past(r.Start, began, ghostLimit)
	})
	if err == nil && !shown {
		err = fmt.Errorf("waiting for %s: ghost is not Ready after %s", ghost, ghostLimit)
	}
	if err == nil {
		_, err = c.round(ctx)
	}
	return err
}

// readyOnNode says whether the node has a running container of the Pod and its get shows it Ready.
func readyOnNode(r record.Round, pod string) bool {
	return slices.ContainsFunc(r.Gets, func(g record.Get) bool {
		return g.Resource == record.ResourcePods && g.Name == pod && g.Pod != nil && g.Pod.Ready
	}) && slices.ContainsFunc(r.Node.Items, func(p record.NodePod) bool {
		return p.Name == pod && slices.ContainsFunc(p.Containers, func(c record.Container) bool {
			return c.State == record.StateRunning
		})
	})
}

// putBack is the second stop. In the break the copy of the first stop goes back.
func (c *Client) putBack(ctx context.Context) error {
	if c.config.Variant == Twin {
		return c.stopEtcd(ctx, record.WhatPutBackNow, "put-back", "now")
	}
	if err := c.stopEtcd(ctx, record.WhatPutBackOld, "put-back", "old"); err != nil {
		return err
	}
	server, err := c.apiServer(ctx)
	if err != nil {
		return fmt.Errorf("asking how old the API server is: %w", err)
	}
	if age := time.Duration(c.config.Now()-server.Created) * time.Microsecond; tooOld(age) {
		return fmt.Errorf("the older copy is back, and the API server is %s old: it has to be younger than %s",
			age.Round(time.Second), youngest)
	}
	return nil
}

// stopEtcd makes a round that reads the programs, runs etcd.sh, and writes the outage line and the
// first get of ghost and list of the Pods that both succeed. A failed script is not tried again:
// nobody knows how far it came.
func (c *Client) stopEtcd(ctx context.Context, what string, args ...string) error {
	if err := c.roundsBeforeStop(ctx, c.config.Now()); err != nil {
		return err
	}
	outage := record.Outage{What: what, Start: c.config.Now()}
	args = append([]string{c.config.EtcdScript}, args...)
	if _, err := c.commandFor(ctx, etcdLimit, "bash", args...); err != nil {
		return fmt.Errorf("stopping etcd for %s: %w", what, err)
	}
	pair, err := c.firstPair(ctx, what)
	if err != nil {
		return err
	}
	outage.Ready = c.config.Now()
	// etcd was away: what a Lease and the kubelet say about that time is not asked.
	c.stops = append(c.stops, stop{start: outage.Start, end: outage.Ready})
	return errors.Join(c.config.Out.Add(outage), c.config.Out.Add(pair))
}

// firstPair asks for ghost and the Pods until both answer. A failed try is no answer.
func (c *Client) firstPair(ctx context.Context, what string) (record.Pair, error) {
	began := c.config.Now()
	for {
		pair := record.Pair{Outage: what, Get: c.get(ctx, record.ResourcePods, ghost), List: c.listPods(ctx)}
		if pair.Get.OK && pair.List.OK {
			return pair, nil
		}
		if past(c.config.Now(), began, backLimit) {
			return pair, fmt.Errorf("no get of %s and list of the Pods succeeded in the %s after %s: %s %s",
				ghost, backLimit, what, pair.Get.Error, pair.List.Error)
		}
		if err := c.config.Sleep(ctx, askAgain); err != nil {
			return pair, err
		}
	}
}
