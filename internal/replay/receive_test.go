package replay

import (
	"fmt"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The model's receive takes one message. This is what each one is for etcd's client:
//   - Created: the first response on that watch's channel, shown only with WithCreatedNotify.
//     It changes no object and no revision.
//   - Change: one response with one event, on the channel of the key's watch.
//   - Progress: one message on the stream, which the client hands to every watch it has. The model
//     moves every ready watch, so one response is taken from the channel of each of them.
func (p *player) receive(before state) error {
	if len(before.Stream) == 0 {
		return fmt.Errorf("receive: the model has nothing on the way")
	}
	switch m := before.Stream[0]; m.tag {
	case "Created":
		return p.created(m.key)
	case "Change":
		return p.changed(change{m.key, m.revision})
	default:
		for _, key := range before.Ready {
			if err := p.progressed(key, p.revision(m.revision)); err != nil {
				return err
			}
		}
		return nil
	}
}

// take gets the next response of a watch and fails unless it is the wanted one.
func (p *player) take(key, want string, is func(clientv3.WatchResponse) bool) (clientv3.WatchResponse, error) {
	response, err := p.client.next(key)
	if err == nil && !is(response) {
		err = fmt.Errorf("%w: watch %s: want %s, got %s", errDiffers, key, want, shown(response))
	}
	return response, err
}

func (p *player) created(key string) error {
	_, err := p.take(key, "created", func(r clientv3.WatchResponse) bool { return r.Created })
	return err
}

func (p *player) changed(c change) error {
	want := p.event(c)
	response, err := p.take(c.key, fmt.Sprintf("%+v", want), func(r clientv3.WatchResponse) bool {
		return len(r.Events) == 1 && want == record.Event{
			Type: r.Events[0].Type.String(), Key: string(r.Events[0].Kv.Key), Revision: r.Events[0].Kv.ModRevision,
		}
	})
	if err != nil {
		return err
	}
	// The copy takes what arrived, not what was wanted, so that compare judges it as well.
	got := response.Events[0]
	line := record.Watch{Type: record.TypeModified, Name: string(got.Kv.Key), Version: version(got.Kv.ModRevision)}
	switch {
	case got.Type == clientv3.EventTypeDelete:
		line.Type = record.TypeDeleted
	case got.IsCreate():
		line.Type = record.TypeAdded
	}
	return p.copies[c.key].Apply(line)
}

func (p *player) progressed(key string, revision int64) error {
	_, err := p.take(key, fmt.Sprintf("progress %d", revision), func(r clientv3.WatchResponse) bool {
		return r.IsProgressNotify() && r.Header.Revision == revision
	})
	if err != nil {
		return err
	}
	return p.copies[key].Apply(record.Watch{Type: record.TypeBookmark, Version: version(revision)})
}
