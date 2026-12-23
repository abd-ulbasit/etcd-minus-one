package replay

import (
	"errors"
	"strings"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/abd-ulbasit/etcd-minus-one/internal/follow"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// compare and take are what every step goes through, so each of their conditions is made to fail
// here, without a network.

func TestCompareRefuses(t *testing.T) {
	// Watch a is open, at the revision the story found, with the object as it was then.
	a := follow.New(record.Objects{{Name: path("a"), Version: "3"}}, "4")
	p := &player{base: 4, initial: map[string]int64{"a": 3}, copies: map[string]*follow.Follower{"a": a}}
	for _, c := range []struct {
		change      string
		edit        func(*state)
		wantMessage string // "" means the state is accepted
	}{
		{"nothing", func(*state) {}, ""},
		{"one more watch in open", func(s *state) { s.Open = []string{"a", "c"} }, "1 watches are open"},
		{"an at for a watch that is not open", func(s *state) { s.At["b"] = 1 }, "watch b is not open"},
		{"a copy for a watch that is not open", func(s *state) { s.Copy["b"] = 1 }, "watch b is not open"},
		{"another watch is the open one", func(s *state) { s.Open = []string{"b"} }, "watch a is not open"},
		{"another at", func(s *state) { s.At["a"] = 1 }, "watch a is at"},
		{"another copy", func(s *state) { s.Copy["a"] = 1 }, "watch a is at"},
	} {
		s := state{Open: []string{"a"}, At: map[string]int{"a": 0, "b": 0}, Copy: map[string]int{"a": 0, "b": 0}}
		c.edit(&s)
		err := p.compare(s)
		if (c.wantMessage == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.wantMessage)) {
			t.Errorf("%s: compare says %v, want %q", c.change, err, c.wantMessage)
		}
	}
	p.copies = map[string]*follow.Follower{"b": a}
	s := state{Open: []string{"a"}, At: map[string]int{}, Copy: map[string]int{}}
	if err := p.compare(s); err == nil || !strings.Contains(err.Error(), "watch a has no copy") {
		t.Errorf("compare without a copy of a: %v", err)
	}
}

// answered is a player whose watch a has exactly one response waiting.
func answered(response clientv3.WatchResponse) *player {
	channel := make(chan clientv3.WatchResponse, 1)
	if response.Header == nil {
		response.Header = &pb.ResponseHeader{} // etcd's client always gives one
	}
	channel <- response
	return &player{plan: plan{target: change{"a", 2}}, client: &client{
		watches: map[string]clientv3.WatchChan{"a": channel}}, copies: map[string]*follow.Follower{
		"a": follow.New(nil, "0")}}
}

func TestReceiveRefusesAnotherMessage(t *testing.T) {
	event := func(typ, key string, revision int64) *clientv3.Event {
		e := &clientv3.Event{Type: clientv3.EventTypePut, Kv: &mvccpb.KeyValue{Key: []byte(path(key)), ModRevision: revision}}
		if typ == record.EventDelete {
			e.Type = clientv3.EventTypeDelete
		}
		return e
	}
	wanted := event(record.EventPut, "a", 1)
	for name, events := range map[string][]*clientv3.Event{
		"another type":     {event(record.EventDelete, "a", 1)},
		"another key":      {event(record.EventPut, "b", 1)},
		"another revision": {event(record.EventPut, "a", 101)},
		"a second event":   {wanted, wanted},
		"no event":         nil,
	} {
		err := answered(clientv3.WatchResponse{Events: events}).changed(change{"a", 1})
		if !errors.Is(err, errDiffers) {
			t.Errorf("%s: changed says %v, want a difference", name, err)
		}
	}
	if err := answered(clientv3.WatchResponse{Events: []*clientv3.Event{wanted}}).changed(change{"a", 1}); err != nil {
		t.Errorf("the wanted change: %v", err)
	}
	err := answered(clientv3.WatchResponse{Events: []*clientv3.Event{wanted}}).created("a")
	if !errors.Is(err, errDiffers) {
		t.Errorf("a change where created is wanted: %v, want a difference", err)
	}
	// A change at the revision of the wanted progress message must not pass for it.
	at1 := clientv3.WatchResponse{Header: &pb.ResponseHeader{Revision: 1}, Events: []*clientv3.Event{wanted}}
	if err := answered(at1).progressed("a", 1); !errors.Is(err, errDiffers) {
		t.Errorf("a change where progress is wanted: %v, want a difference", err)
	}
}
