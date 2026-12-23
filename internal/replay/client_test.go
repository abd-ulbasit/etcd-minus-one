package replay

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.uber.org/zap"

	"github.com/abd-ulbasit/etcd-minus-one/internal/follow"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// errDiffers marks what the client saw that the model does not say: a result, not a broken test.
var errDiffers = errors.New("the client and the model differ")

func path(key string) string { return "/registry/configmaps/default/" + key }

// client is one etcd client with its watches. Both watches use one context, so etcd's client puts
// them on one stream. A reconnect throws all of it away, and with it every message on the way.
type client struct {
	etcd    *clientv3.Client
	ctx     context.Context
	cancel  context.CancelFunc
	watches map[string]clientv3.WatchChan
}

func dial(addr string) (*client, error) {
	// The client complains on its own log when a test closes it. That is expected here.
	etcd, err := clientv3.New(clientv3.Config{Endpoints: []string{addr}, Logger: zap.NewNop()})
	if err != nil {
		return nil, fmt.Errorf("connecting to minus at %s: %w", addr, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	return &client{etcd: etcd, ctx: ctx, cancel: cancel, watches: map[string]clientv3.WatchChan{}}, nil
}

func (c *client) close() error {
	c.cancel()
	return c.etcd.Close()
}

// list reads one key as it was at a revision, and starts a copy from it.
func (c *client) list(key string, revision int64) (*follow.Follower, error) {
	got, err := c.etcd.Get(c.ctx, path(key), clientv3.WithRev(revision))
	if err != nil {
		return nil, fmt.Errorf("reading %s at revision %d: %w", key, revision, err)
	}
	var objects record.Objects
	for _, kv := range got.Kvs {
		objects = append(objects, record.Object{Name: string(kv.Key), Version: version(kv.ModRevision)})
	}
	return follow.New(objects, version(revision)), nil
}

// watch returns once etcd has the watch. The "created" message then waits in the channel, because
// the client is asked to show it: it is the model's Created, taken by a later step.
func (c *client) watch(key string, from int64) {
	c.watches[key] = c.etcd.Watch(c.ctx, path(key), clientv3.WithRev(from), clientv3.WithCreatedNotify())
}

// next is the next message the client has for one watch.
func (c *client) next(key string) (clientv3.WatchResponse, error) {
	select {
	case response, open := <-c.watches[key]:
		if !open || response.Err() != nil {
			return response, fmt.Errorf("watch %s ended: %v, client context: %v", key, response.Err(), c.ctx.Err())
		}
		return response, nil
	case <-time.After(guard):
		return clientv3.WatchResponse{}, fmt.Errorf("watch %s: no message arrived", key)
	}
}

func version(revision int64) string { return strconv.FormatInt(revision, 10) }

// shown says what a response is, for a message about a difference.
func shown(r clientv3.WatchResponse) string {
	text := fmt.Sprintf("created=%v progress=%v revision=%d", r.Created, r.IsProgressNotify(), r.Header.Revision)
	for _, e := range r.Events {
		text += fmt.Sprintf(" %s %s@%d", e.Type, e.Kv.Key, e.Kv.ModRevision)
	}
	return text
}
