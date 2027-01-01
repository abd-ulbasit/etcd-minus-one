package minus

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fakeetcd"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	keep  = "/registry/configmaps/default/keep"
	ghost = "/registry/configmaps/default/ghost"
)

// logged is a proxy that writes its message log to a file, as cmd/minus does.
type logged struct {
	server *grpc.Server
	addr   string
	path   string
	writer *record.Writer
}

// start builds a proxy with a message log in front of etcd. late < 0 means no flag.
func start(t *testing.T, etcd string, late time.Duration, dial ...grpc.DialOption) *logged {
	t.Helper()
	p := &logged{path: filepath.Join(t.TempDir(), "minus.jsonl")}
	file, err := os.Create(p.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	run := record.Run{ID: "r1", Part: record.PartA, Commit: "unknown", Format: record.Format2, Setting: &record.Setting{}}
	if p.writer, err = record.NewWriter(file, record.MinusFile, run); err != nil {
		t.Fatal(err)
	}
	o := Options{Etcd: etcd, Requests: &syncBuffer{}, Log: p.writer, dial: dial}
	if late >= 0 {
		flag, err := breaks.Parse("DELETE:"+ghost, late)
		if err != nil {
			t.Fatal(err)
		}
		o.Break = breaks.New(flag)
	}
	if p.server, err = New(o); err != nil {
		t.Fatal(err)
	}
	p.addr = serve(t, p.server)
	return p
}

// finished stops the proxy as SIGTERM does, ends the log and reads it back.
func (p *logged) finished(t *testing.T) record.Log {
	t.Helper()
	p.server.Stop()
	if err := p.writer.End(); err != nil {
		t.Fatal(err)
	}
	log, err := record.ReadLog(p.path)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

// watch opens a watch with a client, and so a stream, of its own, and waits until etcd has it.
// It returns the changes as "TYPE key", one at a time, and a function that leaves.
func watch(t *testing.T, addr, key string, options ...clientv3.OpOption) (<-chan string, func()) {
	t.Helper()
	client, err := clientv3.New(clientv3.Config{Endpoints: []string{addr}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	responses := client.Watch(ctx, key, append(options, clientv3.WithCreatedNotify())...)
	if first := <-responses; !first.Created {
		t.Fatalf("watch of %s: %v, want it created", key, first.Err())
	}
	changes := make(chan string, 100)
	go func() {
		defer close(changes)
		for response := range responses {
			for _, e := range response.Events {
				changes <- e.Type.String() + " " + string(e.Kv.Key)
			}
		}
	}()
	leave := func() {
		cancel()
		client.Close()
	}
	t.Cleanup(leave)
	return changes, leave
}

func next(t *testing.T, changes <-chan string, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-changes:
			if got != w {
				t.Fatalf("got the change %q, want %q", got, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no change arrived, want %q", w)
		}
	}
}

// story writes a create of ghost, its delete and then keep.
func story(etcd *fakeetcd.Server) {
	etcd.Write("PUT", ghost)
	etcd.Write("DELETE", ghost)
	etcd.Write("PUT", keep)
}

func TestHidesTheChangeAlsoAfterAReconnect(t *testing.T) {
	etcd := fakeetcd.Start(t)
	p := start(t, etcd.Addr(), 0)
	changes, leave := watch(t, p.addr, "/registry/", clientv3.WithPrefix())
	story(etcd)
	etcd.Send(ghost)
	next(t, changes, "PUT "+ghost)
	etcd.Disconnect() // the client comes back and asks again from after the last change it got
	for deadline := time.Now().Add(5 * time.Second); etcd.Watches() != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the client did not reconnect")
		}
	}
	etcd.Send(ghost) // the delete
	etcd.Send(keep)
	next(t, changes, "PUT "+keep)
	leave()

	// A new watch from the start of the story. It must not get the delete back either.
	for deadline := time.Now().Add(5 * time.Second); etcd.Watches() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first watch did not end")
		}
	}
	changes, _ = watch(t, p.addr, "/registry/", clientv3.WithPrefix(), clientv3.WithRev(2))
	etcd.Send(ghost)
	etcd.Send(ghost)
	etcd.Send(keep)
	next(t, changes, "PUT "+ghost, "PUT "+keep)

	hidden := 0
	for _, m := range p.finished(t).Messages() {
		if m.Did == record.DidNothing {
			continue
		}
		hidden++
		want := record.Events{{Type: record.EventDelete, Key: ghost, Revision: 3, Created: record.Number{Set: true}}}
		if m.Did != record.DidHid || m.TOut != 0 || m.HashOut != "" || !slices.Equal(m.EventsIn, want) || len(m.EventsOut) != 0 {
			t.Errorf("the line of a hidden change: %+v %+v", m, m.WatchResponse)
		}
	}
	if hidden != 2 {
		t.Errorf("%d lines say the flag did something, want 2", hidden)
	}
}

// No clock decides here: the change is held for an hour, so whatever arrives did not wait for it.
func TestOtherStreamsGoOnWhileAChangeIsHeld(t *testing.T) {
	etcd := fakeetcd.Start(t)
	p := start(t, etcd.Addr(), time.Hour)
	held, _ := watch(t, p.addr, ghost)
	other, _ := watch(t, p.addr, keep)
	story(etcd)
	etcd.Send(ghost)
	next(t, held, "PUT "+ghost)
	etcd.Send(ghost) // the delete, which is held
	etcd.Send(keep)
	next(t, other, "PUT "+keep)
	// The first may have passed before minus began to wait. These come well after it did.
	for range 3 {
		etcd.Write("PUT", keep)
		etcd.Send(keep)
		next(t, other, "PUT "+keep)
	}
	if len(held) != 0 {
		t.Errorf("the held change did not wait: %q", <-held)
	}
}

// Every time here is a lower bound or an order, so a machine that pauses cannot fail it.
func TestTwinDeliversEverythingLateAndInOrder(t *testing.T) {
	const late = time.Second
	etcd := fakeetcd.Start(t)
	p := start(t, etcd.Addr(), late)
	held, _ := watch(t, p.addr, ghost)
	story(etcd)
	etcd.Send(ghost)
	next(t, held, "PUT "+ghost)
	sent := time.Now()
	etcd.Send(ghost) // the delete, which is held
	etcd.Write("PUT", ghost)
	etcd.Send(ghost) // and one behind it
	next(t, held, "DELETE "+ghost)
	if waited := time.Since(sent); waited < late {
		t.Errorf("the change arrived after %v, want %v or more", waited, late)
	}
	next(t, held, "PUT "+ghost)

	var did []string
	var held1 record.Message // the line of the held change
	behind := 0
	for _, m := range p.finished(t).Messages() {
		if m.Dir != record.DirResponse {
			continue
		}
		if m.HashIn != m.HashOut || !slices.Equal(m.EventsIn, m.EventsOut) {
			t.Errorf("the twin changed a message: %+v %+v", m, m.WatchResponse)
		}
		if m.Did != record.DidNothing {
			did, held1 = append(did, m.Did), m
			if waited := time.Duration(m.TOut-m.TIn) * time.Microsecond; waited < late {
				t.Errorf("the log says the held change left after %v", waited)
			}
		} else if m.Stream == held1.Stream && m.Pos > held1.Pos {
			behind++
			if m.TOut < held1.TOut {
				t.Errorf("behind the held change %+v: %+v", held1, m)
			}
		}
	}
	if behind != 1 {
		t.Errorf("%d lines behind the held one, want 1", behind)
	}
	if !slices.Equal(did, []string{record.DidHeld}) {
		t.Errorf("the flag did %q, want one held", did)
	}
}
