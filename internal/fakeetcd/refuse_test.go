package fakeetcd

import (
	"fmt"
	"strings"
	"sync"
	"testing"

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

func TestAWatchThatAsksForMoreThanWeServeFailsTheTest(t *testing.T) {
	for name, opt := range map[string]clientv3.OpOption{
		"previous value": clientv3.WithPrevKV(),
		"filter":         clientv3.WithFilterDelete(),
	} {
		f := &failures{TB: t}
		s := Start(f)
		c, ctx := connect(t, s)
		ch := c.Watch(ctx, "a", opt)
		if got := next(t, ch); !strings.HasPrefix(got, "error ") {
			t.Errorf("%s: got %q, want an error", name, got)
		}
		f.want(t, "not served")
	}
}

func TestDisconnectWithNoStreamFailsTheTest(t *testing.T) {
	f := &failures{TB: t}
	Start(f).Disconnect()
	f.want(t, "no watch stream")
}
