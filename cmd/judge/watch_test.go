package main

import (
	"context"
	"errors"
	"flag"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
)

var seed = flag.Uint64("seed", 0, "replay the random orders with this seed; 0 takes one from the clock")

// upToDate is a progress message, change a response with one change.
func upToDate(revision int64) clientv3.WatchResponse {
	return clientv3.WatchResponse{Header: &pb.ResponseHeader{Revision: revision}}
}

func change(revision int64) clientv3.WatchResponse {
	response := upToDate(revision)
	response.Events = []*clientv3.Event{{Kv: &mvccpb.KeyValue{ModRevision: revision}}}
	return response
}

func heard(t *testing.T, responses []clientv3.WatchResponse) (*follower, error) {
	t.Helper()
	channel := make(chan clientv3.WatchResponse, len(responses))
	for _, response := range responses {
		channel <- response
	}
	close(channel)
	f := &follower{ask: func(context.Context) error { return nil }, responses: channel}
	return f, f.until(context.Background(), 5, 5)
}

// In row 4 "up to date" overtakes the held change. The wait must go on until the change is here.
func TestUntilWantsBothTheChangeAndTheWordThatItIsAll(t *testing.T) {
	for name, c := range map[string]struct {
		responses []clientv3.WatchResponse
		ok        bool
	}{
		"nothing":                        {nil, false},
		"the change alone":               {[]clientv3.WatchResponse{change(5)}, false},
		"up to date alone":               {[]clientv3.WatchResponse{upToDate(5)}, false},
		"up to date before the change":   {[]clientv3.WatchResponse{upToDate(5), change(4)}, false},
		"the change, up to date earlier": {[]clientv3.WatchResponse{upToDate(4), change(5)}, false},
		"overtaken, then the change":     {[]clientv3.WatchResponse{upToDate(5), change(5)}, true},
		"the change, then up to date":    {[]clientv3.WatchResponse{change(5), upToDate(5)}, true},
	} {
		if _, err := heard(t, c.responses); (err == nil) != c.ok {
			t.Errorf("%s: got %v, want ok=%v", name, err, c.ok)
		}
	}
}

func TestUntilInManyOrders(t *testing.T) {
	first := *seed
	if first == 0 {
		first = uint64(time.Now().UnixNano())
	}
	t.Logf("seed %d", first)
	random := rand.New(rand.NewPCG(first, 0))
	for range 2000 {
		var responses []clientv3.WatchResponse
		for range random.IntN(6) {
			response := upToDate(3 + random.Int64N(5))
			if random.IntN(2) == 0 {
				response = change(3 + random.Int64N(5))
			}
			responses = append(responses, response)
		}
		there := func(progress bool) bool {
			return slices.ContainsFunc(responses, func(r clientv3.WatchResponse) bool {
				return r.IsProgressNotify() == progress && r.Header.Revision >= 5
			})
		}
		if _, err := heard(t, responses); (err == nil) != (there(true) && there(false)) {
			t.Fatalf("seed %d: %+v: got %v", first, responses, err)
		}
	}
}

func TestUntilFailsWhenItCannotAskOrTheWatchFails(t *testing.T) {
	f := &follower{ask: func(context.Context) error { return errors.New("no stream") }, responses: nil}
	if err := f.until(context.Background(), 0, 1); err == nil || !strings.Contains(err.Error(), "no stream") {
		t.Errorf("asking: got %v", err)
	}
	broken := clientv3.WatchResponse{CompactRevision: 3}
	if _, err := heard(t, []clientv3.WatchResponse{broken}); err == nil || !strings.Contains(err.Error(), "ended early") {
		t.Errorf("an error on the watch: got %v", err)
	}
	over, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	silent := &follower{ask: func(context.Context) error { return nil }}
	if err := silent.until(over, 0, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("silence: got %v", err)
	}
}
