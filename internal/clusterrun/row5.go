package clusterrun

// The steps of row 5: one client sets a new mark in the template of a Deployment, and half a second
// later another one asks for a second replica. minus takes the condition out of the first write.

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// apart is from the start of the first patch to that of the second. The judge wants half a
	// second or more, and this is a little longer.
	apart = 510 * time.Millisecond
	// other is who sends the second patch, as the file says it.
	other = "other client"
)

// row5 gives the last request of the row.
func (c *Client) row5(ctx context.Context) (record.Request, error) {
	var none record.Request
	if _, err := c.create(ctx, record.ResourcePods, keep, ""); err != nil {
		return none, err
	}
	if _, err := c.createWorkload(ctx, record.ResourceDeployments); err != nil {
		return none, err
	}
	// Quiet includes the status that the controller writes: the object is in both lists.
	if _, err := c.waitUntilQuiet(ctx, rowQuiet, keep+" and a Pod of "+appName, keepAndWebRun); err != nil {
		return none, err
	}
	// No round from GO to the second patch: nothing is to happen between them.
	if _, err := c.create(ctx, record.ResourceConfigMaps, marker, ""); err != nil {
		return none, err
	}
	return c.twoPatches(ctx)
}

// keepAndWebRun says whether keep and a Pod of the Deployment run, whose name Kubernetes makes up.
func keepAndWebRun(r record.Round) bool {
	return runs(r, keep) && slices.ContainsFunc(r.After.Pods.Items, func(p record.Pod) bool {
		return strings.HasPrefix(p.Name, appName+"-") && runs(r, p.Name)
	})
}

// restOfApart is how long is still to wait at now, when the first patch was sent at at.
func restOfApart(now, at int64) time.Duration { return apart - time.Duration(now-at)*time.Microsecond }

// patched is how a patch ended.
type patched struct {
	q   record.Request
	err error
}

// ahead is a request on its own way: nothing waits for its answer yet.
type ahead struct {
	// started gets the time the request was sent at. It is closed once the answer is in done, so
	// with nothing in it the request failed before it was sent.
	started chan int64
	done    chan patched
}

// sendAhead runs send on its own. send calls started with its start time taken, just before it sends.
func (c *Client) sendAhead(send func(started func()) (record.Request, error)) ahead {
	a := ahead{make(chan int64, 1), make(chan patched, 1)}
	go func() {
		q, err := send(func() { a.started <- c.config.Now() })
		a.done <- patched{q, err}
		close(a.started)
	}()
	return a
}

// sentAt waits until the request is sent and says when. false: it failed before that. It reads
// started alone: an answer may be here already, and a select of the two would pick one at random.
func (a ahead) sentAt() (int64, bool) {
	at, sent := <-a.started
	return at, sent
}

// twoPatches sends the second patch without waiting for the answer to the first: in a break and a
// twin that answer is held back for 2 seconds. It gives the request that was answered last.
func (c *Client) twoPatches(ctx context.Context) (record.Request, error) {
	patch := c.sendAhead(func(started func()) (record.Request, error) {
		return c.setTemplate(ctx, record.ResourceDeployments, started)
	})
	at, sent := patch.sentAt()
	if !sent {
		first := <-patch.done
		return first.q, first.err
	}
	var second record.Request
	err := c.config.Sleep(ctx, restOfApart(c.config.Now(), at))
	if err == nil {
		second, err = c.setReplicas(ctx, record.ResourceDeployments, 2)
	}
	// Also after an error: the line of the first is written before we go on.
	first := <-patch.done
	if err := errors.Join(first.err, err); err != nil {
		return first.q, err
	}
	return slices.MaxFunc([]record.Request{first.q, second}, func(a, b record.Request) int {
		return cmp.Compare(a.End, b.End)
	}), nil
}
