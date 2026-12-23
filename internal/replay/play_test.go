package replay

import (
	"fmt"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fakeetcd"
	"github.com/abd-ulbasit/etcd-minus-one/internal/follow"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// player is one story being played.
type player struct {
	etcd   *fakeetcd.Server
	minus  *proxy
	client *client
	copies map[string]*follow.Follower // one per open watch. A reconnect keeps them.

	plan plan
	// base is the revision at which the story starts: both keys exist, so that any write can be a
	// DELETE. The model's revision r is base + r.
	base    int64
	initial map[string]int64 // the revision of each key as the story found it
	// What the checks of minus's log need.
	drops   int // dropChange steps played
	clients int // clients that opened a watch, so the Watch streams minus should have seen
	played  int
}

func (p *player) revision(model int) int64 { return p.base + int64(model) }

// event is one write of the story as etcd sends it.
func (p *player) event(c change) record.Event {
	typ := record.EventPut
	if c == p.plan.target {
		typ = record.EventDelete
	}
	return record.Event{Type: typ, Key: path(c.key), Revision: p.revision(c.revision)}
}

// newPlayer starts a scripted etcd, minus and a client. late < 0 means minus has no flag.
func newPlayer(t *testing.T, pl plan, late time.Duration) (*player, error) {
	t.Helper()
	p := &player{etcd: fakeetcd.Start(t), plan: pl, copies: map[string]*follow.Follower{}, initial: map[string]int64{}}
	for _, k := range keys {
		p.base = p.etcd.Write("PUT", path(k))
		p.initial[k] = p.base
	}
	var flag *breaks.Flag
	if late >= 0 {
		f, err := breaks.Parse(record.EventDelete+":"+path(pl.target.key), late)
		if err != nil {
			return nil, err
		}
		flag = &f
	}
	var err error
	if p.minus, err = startProxy(t, p.etcd.Addr(), flag); err != nil {
		return nil, err
	}
	if p.client, err = dial(p.minus.addr); err != nil {
		return nil, err
	}
	t.Cleanup(func() { p.client.close() }) // the last one: earlier ones are closed by reconnect
	return p, nil
}

// step plays the action that leads from one state of the model to the next.
func (p *player) step(before, after state) error {
	switch after.Action {
	case "write":
		return p.write(after)
	case "openWatch":
		return p.openWatch(after.K, p.base+after.R)
	case "sendChange":
		p.etcd.Send(path(after.K)) // no wait: a held change must still be held at the next step
	case "dropChange":
		p.etcd.Send(path(after.K))
		p.drops++
		return p.minus.await(p.event(p.plan.target), p.drops)
	case "sendProgress":
		p.etcd.Progress()
	case "receive":
		return p.receive(before)
	case "reconnect":
		return p.reconnect(after)
	default:
		return fmt.Errorf("cannot play the action %q", after.Action)
	}
	return nil
}

func (p *player) write(after state) error {
	c := change{after.K, len(after.Log)}
	want := p.event(c)
	if got := p.etcd.Write(want.Type, want.Key); got != want.Revision {
		return fmt.Errorf("writing %+v: etcd gave it revision %d", c, got)
	}
	return nil
}

func (p *player) openWatch(key string, revision int64) error {
	copied, err := p.client.list(key, revision)
	if err != nil {
		return err
	}
	if len(p.client.watches) == 0 {
		p.clients++
	}
	p.copies[key] = copied
	p.client.watch(key, revision+1)
	return nil
}

// reconnect does what the model's does: messages on the way are lost, and every open watch starts
// again from the revision its client is at, ready at once. etcd's client would keep what it has
// already received, so the whole client is replaced.
func (p *player) reconnect(after state) error {
	if err := p.client.close(); err != nil {
		return fmt.Errorf("closing the client: %w", err)
	}
	// The old watches end at the scripted etcd a moment later, and it has no signal for that.
	// Asking again is safe: nothing depends on how long it takes.
	for deadline := time.Now().Add(guard); p.etcd.Watches() != 0; <-time.After(time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("reconnect: %d old watches never ended", p.etcd.Watches())
		}
	}
	var err error
	if p.client, err = dial(p.minus.addr); err != nil {
		return err
	}
	p.clients++
	for _, key := range after.Open {
		p.client.watch(key, p.revision(after.At[key])+1)
		if err := p.created(key); err != nil {
			return err
		}
	}
	return nil
}
