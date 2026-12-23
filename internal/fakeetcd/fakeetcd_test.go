package fakeetcd

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.uber.org/zap"
)

// patience bounds every wait, so that a lost message fails the test and does not hang it.
const patience = 10 * time.Second

func connect(t *testing.T, s *Server) (*clientv3.Client, context.Context) {
	t.Helper()
	c, err := clientv3.New(clientv3.Config{Endpoints: []string{s.Addr()}, Logger: zap.NewNop()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	t.Cleanup(func() {
		cancel()
		// etcd's client can hang in Close after a server answered wrongly. Fail, do not hang.
		closed := make(chan error, 1)
		go func() { closed <- c.Close() }()
		select {
		case <-closed:
		case <-time.After(patience):
			t.Error("the etcd client did not close")
		}
	})
	return c, ctx
}

// next describes the next response on a watch in one line.
func next(t *testing.T, ch clientv3.WatchChan) string {
	t.Helper()
	select {
	case r, ok := <-ch:
		switch {
		case !ok:
			return "closed"
		case r.Err() != nil:
			return "error " + r.Err().Error()
		case r.IsProgressNotify():
			return fmt.Sprintf("progress %d", r.Header.Revision)
		}
		line := ""
		for _, e := range r.Events {
			line += fmt.Sprintf("%s %s %d", e.Type, e.Kv.Key, e.Kv.ModRevision)
		}
		return line
	case <-time.After(patience):
		t.Fatal("no response on the watch")
		return ""
	}
}

func expect(t *testing.T, ch clientv3.WatchChan, want ...string) {
	t.Helper()
	for _, w := range want {
		if got := next(t, ch); got != w {
			t.Fatalf("got %q, want %q", got, w)
		}
	}
}

func waitForWatches(t *testing.T, s *Server, n int) {
	t.Helper()
	deadline := time.Now().Add(patience)
	for s.Watches() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d watches open, want %d", s.Watches(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAWatchGetsExactlyWhatWasSentInOrder(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	first := s.Write("PUT", "a")
	ch := c.Watch(ctx, "a", clientv3.WithRev(first), clientv3.WithProgressNotify())
	second := s.Write("DELETE", "a")
	third := s.Write("PUT", "a")
	// Nothing has been sent: the progress message must be the first thing to arrive.
	s.Progress()
	expect(t, ch, fmt.Sprintf("progress %d", third))

	// That progress message moved the client past all three, but not the server's list of what it
	// still owes. So a test can send a change after the progress message that claimed it.
	s.Send("a")
	s.Send("a")
	s.Progress()
	expect(t, ch, fmt.Sprintf("PUT a %d", first), fmt.Sprintf("DELETE a %d", second), fmt.Sprintf("progress %d", third))
}

func TestTwoWatchesOnOneStreamEachGetTheirOwnKey(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	a := c.Watch(ctx, "a", clientv3.WithProgressNotify())
	b := c.Watch(ctx, "b", clientv3.WithProgressNotify())
	ra := s.Write("PUT", "a")
	rb := s.Write("PUT", "b")
	s.Send("b")
	s.Send("a")
	s.Progress()
	progress := fmt.Sprintf("progress %d", rb)
	expect(t, a, fmt.Sprintf("PUT a %d", ra), progress)
	expect(t, b, fmt.Sprintf("PUT b %d", rb), progress)
	if n := s.Watches(); n != 2 {
		t.Errorf("Watches() = %d, want 2", n)
	}

	// The client creates its watches again one at a time and matches each answer to one of them.
	ra, rb = s.Write("PUT", "a"), s.Write("PUT", "b")
	s.Disconnect()
	waitForWatches(t, s, 2)
	s.Send("a")
	s.Send("b")
	expect(t, a, fmt.Sprintf("PUT a %d", ra))
	expect(t, b, fmt.Sprintf("PUT b %d", rb))
}

func TestAWatchFromNowIsNotOwedWhatCameBefore(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	s.Write("PUT", "a")
	ch := c.Watch(ctx, "a")
	after := s.Write("PUT", "a")
	s.Send("a")
	expect(t, ch, fmt.Sprintf("PUT a %d", after))
}

// A watch that started from "now" and has seen nothing asks again from the revision it was created
// at, not the one after. etcd's client does that, so the write at that revision comes a second time.
func TestAWatchFromNowResumesAtTheRevisionItWasCreatedAt(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	before := s.Write("PUT", "a")
	ch := c.Watch(ctx, "a")
	s.Disconnect()
	waitForWatches(t, s, 1)
	s.Send("a")
	expect(t, ch, fmt.Sprintf("PUT a %d", before))
}

func TestAWatchResumesAfterTheLastRevisionItSaw(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	ch := c.Watch(ctx, "a", clientv3.WithProgressNotify())
	first := s.Write("PUT", "a")
	s.Send("a")
	second := s.Write("PUT", "a")
	s.Disconnect()
	waitForWatches(t, s, 1)
	s.Send("a")
	// Had the client asked from further back, the first change would be here again.
	expect(t, ch, fmt.Sprintf("PUT a %d", first), fmt.Sprintf("PUT a %d", second))

	// A progress message moves the resume point too.
	s.Write("PUT", "a")
	s.Progress()
	expect(t, ch, fmt.Sprintf("progress %d", second+1))
	fourth := s.Write("PUT", "a")
	s.Disconnect()
	waitForWatches(t, s, 1)
	s.Send("a")
	expect(t, ch, fmt.Sprintf("PUT a %d", fourth))
}

// A reader takes an event's header revision as how far it is up to date. With later changes still
// owed it must be the revision of the change sent, not of the store.
func TestAnEventCarriesItsOwnRevisionAndADeleteOnlyKeyAndRevision(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	ch := c.Watch(ctx, "a", clientv3.WithRev(1))
	s.Write("PUT", "a")
	s.Write("PUT", "a")
	deleted := s.Write("DELETE", "a")
	s.Write("PUT", "a") // never sent
	for rev := int64(2); rev <= deleted; rev++ {
		s.Send("a")
		select {
		case r := <-ch:
			if r.Header.Revision != rev || len(r.Events) != 1 || r.Events[0].Kv.ModRevision != rev {
				t.Fatalf("header revision %d with events %v, want both at %d", r.Header.Revision, r.Events, rev)
			}
			if kv := r.Events[0].Kv; rev == deleted && (kv.CreateRevision != 0 || kv.Version != 0) {
				t.Errorf("delete has create revision %d and version %d, want 0 and 0", kv.CreateRevision, kv.Version)
			}
		case <-ctx.Done():
			t.Fatal("no response on the watch")
		}
	}
}

func TestCancelClosesOneWatch(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	short, cancel := context.WithCancel(ctx)
	a := c.Watch(short, "a")
	b := c.Watch(ctx, "b")
	waitForWatches(t, s, 2)
	cancel()
	expect(t, a, "closed")
	waitForWatches(t, s, 1)
	// The other watch is left, on the same stream.
	left := s.Write("PUT", "b")
	s.Send("b")
	expect(t, b, fmt.Sprintf("PUT b %d", left))

	// A progress request is accepted and not answered. The server takes requests in order, so once
	// the next watch is created it has dealt with that one, and an answer would be on b by now.
	if err := c.RequestProgress(ctx); err != nil {
		t.Fatal(err)
	}
	c.Watch(ctx, "d")
	after := s.Write("PUT", "b")
	s.Send("b")
	expect(t, b, fmt.Sprintf("PUT b %d", after))
}

func TestAWatchOfARangeGetsEachKeyItCovers(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	ch := c.Watch(ctx, "dir/", clientv3.WithPrefix())
	one := s.Write("PUT", "dir/one")
	two := s.Write("PUT", "dir/two")
	s.Send("dir/two")
	s.Send("dir/one")
	expect(t, ch, fmt.Sprintf("PUT dir/two %d", two), fmt.Sprintf("PUT dir/one %d", one))
}

// list also returns the revision in the header, which says how current the answer's sender is.
func list(t *testing.T, c *clientv3.Client, ctx context.Context, key string, opts ...clientv3.OpOption) (int64, []string) {
	t.Helper()
	r, err := c.Get(ctx, key, opts...)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, kv := range r.Kvs {
		out = append(out, fmt.Sprintf("%s mod=%d create=%d version=%d", kv.Key, kv.ModRevision, kv.CreateRevision, kv.Version))
	}
	if r.Count != int64(len(r.Kvs)) {
		t.Errorf("count %d for %d keys", r.Count, len(r.Kvs))
	}
	return r.Header.Revision, out
}

func TestRangeGivesTheStateAtARevision(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	s.Write("PUT", "b")         // 2
	s.Write("PUT", "a")         // 3
	s.Write("PUT", "b")         // 4
	s.Write("DELETE", "a")      // 5
	last := s.Write("PUT", "a") // 6
	for _, tc := range []struct {
		key  string
		opts []clientv3.OpOption
		want []string
	}{
		{"a", nil, []string{"a mod=6 create=6 version=1"}},
		{"a", []clientv3.OpOption{clientv3.WithRev(4)}, []string{"a mod=3 create=3 version=1"}},
		{"a", []clientv3.OpOption{clientv3.WithRev(5)}, []string{}},
		{"b", []clientv3.OpOption{clientv3.WithRev(last)}, []string{"b mod=4 create=2 version=2"}},
		{"a", []clientv3.OpOption{clientv3.WithRange("b"), clientv3.WithRev(4)}, []string{"a mod=3 create=3 version=1"}},
		{"a", []clientv3.OpOption{clientv3.WithFromKey()}, []string{"a mod=6 create=6 version=1", "b mod=4 create=2 version=2"}},
	} {
		// As in etcd, the header has the current revision, also for a read at an old one.
		if at, got := list(t, c, ctx, tc.key, tc.opts...); at != last || !slices.Equal(got, tc.want) {
			t.Errorf("Get %q: got %q at revision %d, want %q at %d", tc.key, got, at, tc.want, last)
		}
	}
	if mod, ok := s.At("a", 4); mod != 3 || !ok {
		t.Errorf("At(a, 4) = %d, %v, want 3, true", mod, ok)
	}
	if mod, ok := s.At("a", 5); mod != 0 || ok {
		t.Errorf("At(a, 5) = %d, %v, want 0, false", mod, ok)
	}
}

func TestRangeRefusesWhatItCannotAnswer(t *testing.T) {
	s := Start(t)
	c, ctx := connect(t, s)
	s.Write("PUT", "a")
	for name, opt := range map[string]clientv3.OpOption{
		"future revision": clientv3.WithRev(99),
		"limit":           clientv3.WithLimit(1),
		"count only":      clientv3.WithCountOnly(),
		"keys only":       clientv3.WithKeysOnly(),
		"sort":            clientv3.WithSort(clientv3.SortByKey, clientv3.SortDescend),
		"mod revision":    clientv3.WithMinModRev(1),
		"create revision": clientv3.WithMaxCreateRev(1),
	} {
		if r, err := c.Get(ctx, "a", opt); err == nil {
			t.Errorf("%s: answered %v, want an error", name, r)
		}
	}
}
