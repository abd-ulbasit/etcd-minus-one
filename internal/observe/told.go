package observe

// What the watches were told, so that a step of a row can wait for one change.

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

type change struct {
	watch         int
	name, version string
}

type told struct {
	mu   sync.Mutex
	seen map[change]bool
	news chan struct{} // closed when seen grows, and then replaced
}

func newTold() *told { return &told{seen: map[change]bool{}, news: make(chan struct{})} }

func (t *told) note(w record.Watch) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seen[change{w.Watch, w.Name, w.Version}] = true
	close(t.news)
	t.news = make(chan struct{})
}

// has says whether the change was told, and gives a channel that is closed at the next news.
func (t *told) has(c change) (bool, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.seen[c], t.news
}

// awaitTold waits until the watch was told of this version of the object, and the line about that
// is written.
func (r *run) awaitTold(ctx context.Context, w *watching, name, version string) error {
	limit := time.After(r.schedule.ToldLimit)
	for {
		// The end of the watch is looked at first: its last events were noted before it.
		ended := stillOpen([]*watching{w})
		seen, news := r.client.told.has(change{w.number, name, version})
		switch {
		case seen:
			return nil
		case ended != nil:
			return ended
		}
		select {
		case <-news:
		case <-w.ended:
		case <-limit:
			return fmt.Errorf("watch %d was not told of %s at version %s within %s",
				w.number, name, version, r.schedule.ToldLimit)
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}
