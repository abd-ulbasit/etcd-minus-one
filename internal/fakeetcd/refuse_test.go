package fakeetcd

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// failures stands in for a test, so that we can see the server fail it.
type failures struct {
	testing.TB
	mu   sync.Mutex
	seen []string
}

func (f *failures) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, fmt.Sprintf(format, args...))
}

func (f *failures) want(t *testing.T, part string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.seen) != 1 || !strings.Contains(f.seen[0], part) {
		t.Errorf("failures %q, want one with %q", f.seen, part)
	}
	f.seen = nil
}

func TestACallThatMakesNoSenseFailsTheTest(t *testing.T) {
	f := &failures{TB: t}
	s := Start(f)
	c, ctx := connect(t, s)

	s.Write("PATCH", "a")
	f.want(t, "PUT or DELETE")
	s.Write("DELETE", "a")
	f.want(t, "does not exist")
	s.At("a", 0)
	f.want(t, "revision 0")
	s.At("a", 2)
	f.want(t, "revision 2")
	s.Progress()
	f.want(t, "no watch")
	s.Send("a")
	f.want(t, "0 watches cover")

	c.Watch(ctx, "a")
	s.Send("a")
	f.want(t, "nothing owed")
	s.Write("PUT", "a")
	s.Send("a")
	s.Send("a")
	f.want(t, "nothing owed")

	c.Watch(ctx, "a")
	s.Send("a")
	f.want(t, "2 watches cover")
}

// The first two we do not serve. etcd itself refuses the others, and a test that computed such a
// start or end got it wrong.
func TestAWatchWeDoNotServeFailsTheTest(t *testing.T) {
	for name, tc := range map[string]struct {
		opt  clientv3.OpOption
		want string
	}{
		"previous value":    {clientv3.WithPrevKV(), "not served"},
		"filter":            {clientv3.WithFilterDelete(), "not served"},
		"negative revision": {clientv3.WithRev(-5), "negative start revision"},
		"end before key":    {clientv3.WithRange("0"), "covers no key"},
		"end at the key":    {clientv3.WithRange("a"), "covers no key"},
	} {
		f := &failures{TB: t}
		s := Start(f)
		c, ctx := connect(t, s)
		ch := c.Watch(ctx, "a", tc.opt)
		if got := next(t, ch); !strings.HasPrefix(got, "error ") {
			t.Errorf("%s: got %q, want an error", name, got)
		}
		f.want(t, tc.want)
	}
}

func TestRangeRefusesAnEmptyKey(t *testing.T) {
	c, ctx := connect(t, Start(t))
	if r, err := c.Get(ctx, ""); !errors.Is(err, rpctypes.ErrEmptyKey) {
		t.Errorf("Get of an empty key: %v, %v, want %v", r, err, rpctypes.ErrEmptyKey)
	}
}

// broken is a stream on which nothing can be sent.
type broken struct{ watchStream }

func (broken) Send(*pb.WatchResponse) error { return errors.New("stream is broken") }

// A message that went nowhere must not look delivered.
func TestAMessageThatCannotBeSentFailsTheTest(t *testing.T) {
	f := &failures{TB: t}
	s := Start(f)
	s.Write("PUT", "a")
	w := &watch{key: []byte("a"), from: 1, sent: map[string]int64{}}
	s.mu.Lock()
	s.streams[&stream{grpc: broken{}, watches: map[int64]*watch{0: w}}] = true
	s.mu.Unlock()
	s.Send("a")
	f.want(t, "stream is broken")
	s.Progress()
	f.want(t, "stream is broken")
}

func TestDisconnectWithNoStreamFailsTheTest(t *testing.T) {
	f := &failures{TB: t}
	Start(f).Disconnect()
	f.want(t, "no watch stream")
}
