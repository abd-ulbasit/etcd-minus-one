package main

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/client"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"google.golang.org/grpc"
)

// standIn is as much of etcd as the traffic of a row that only puts asks for. It sends watch messages only
// when it is asked for progress, so that a test decides what "up to date" overtakes.
type standIn struct {
	pb.UnimplementedKVServer
	pb.UnimplementedWatchServer

	silent bool   // never answers a request for progress, and calls giveUp after the third
	hold   string // the first change of this key, and those behind it, wait for three progress messages
	giveUp context.CancelFunc

	mu                  sync.Mutex
	keys                map[string]*mvccpb.KeyValue
	log                 []*mvccpb.Event
	sent, asked, passed int
	writes              int // transactions that arrived
}

func (s *standIn) header() *pb.ResponseHeader {
	return &pb.ResponseHeader{Revision: int64(len(s.log)) + 1}
}

func (s *standIn) read(key []byte) *pb.RangeResponse {
	response := &pb.RangeResponse{Header: s.header()}
	if kv := s.keys[string(key)]; kv != nil {
		response.Kvs, response.Count = []*mvccpb.KeyValue{kv}, 1
	}
	return response
}

func (s *standIn) Range(_ context.Context, r *pb.RangeRequest) (*pb.RangeResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(r.Key), nil
}

// Txn serves "if the key was last changed at this revision, put it, else read it".
func (s *standIn) Txn(_ context.Context, r *pb.TxnRequest) (*pb.TxnResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	key := r.Compare[0].Key
	if s.keys[string(key)].GetModRevision() != r.Compare[0].GetModRevision() {
		return &pb.TxnResponse{Header: s.header(), Responses: []*pb.ResponseOp{
			{Response: &pb.ResponseOp_ResponseRange{ResponseRange: s.read(key)}},
		}}, nil
	}
	revision := int64(len(s.log)) + 2
	kv := &mvccpb.KeyValue{Key: key, ModRevision: revision, CreateRevision: revision, Version: 1,
		Value: r.Success[0].GetRequestPut().GetValue()}
	if old := s.keys[string(key)]; old != nil {
		kv.CreateRevision, kv.Version = old.CreateRevision, old.Version+1
	}
	s.keys[string(key)], s.log = kv, append(s.log, &mvccpb.Event{Kv: kv})
	return &pb.TxnResponse{Header: s.header(), Succeeded: true, Responses: []*pb.ResponseOp{
		{Response: &pb.ResponseOp_ResponsePut{ResponsePut: &pb.PutResponse{Header: s.header()}}},
	}}, nil
}

func (s *standIn) Watch(stream grpc.BidiStreamingServer[pb.WatchRequest, pb.WatchResponse]) error {
	for {
		request, err := stream.Recv()
		if err != nil {
			return err
		}
		for _, response := range s.answer(request) {
			if err := stream.Send(response); err != nil {
				return err
			}
		}
	}
}

func (s *standIn) answer(request *pb.WatchRequest) []*pb.WatchResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	if request.GetCreateRequest() != nil {
		return []*pb.WatchResponse{{Header: s.header(), Created: true}}
	}
	if request.GetProgressRequest() == nil {
		return nil
	}
	s.asked++
	if s.silent {
		if s.asked == 3 {
			s.giveUp()
		}
		return nil
	}
	until := s.sent
	for until < len(s.log) && (string(s.log[until].Kv.Key) != s.hold || s.passed >= 3) {
		until++
	}
	var responses []*pb.WatchResponse
	if until > s.sent {
		responses = append(responses, &pb.WatchResponse{Header: s.header(), Events: s.log[s.sent:until]})
	}
	if s.sent = until; until < len(s.log) {
		s.passed++
	}
	return append(responses, &pb.WatchResponse{Header: s.header(), WatchId: clientv3.InvalidWatchID})
}

// against runs the traffic of a row against the stand-in and returns the story and the revisions of
// the changes that the watch was given. A row below 0 is that row of a cluster.
func against(t *testing.T, s *standIn, row int, outages ...string) (*story, []int64, error) {
	t.Helper()
	return againstPlan(t, s, planned(t, row), outages...)
}

func againstPlan(t *testing.T, s *standIn, p plan, outages ...string) (*story, []int64, error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	s.keys = map[string]*mvccpb.KeyValue{}
	pb.RegisterKVServer(server, s)
	pb.RegisterWatchServer(server, s)
	go func() {
		if err := server.Serve(listener); err != nil {
			t.Log(err) // a server stopped before it began says so
		}
	}()
	t.Cleanup(server.Stop)
	// Only to end a test that hangs: every wait in these tests ends by what the stand-in does.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	s.giveUp = cancel
	ids := identity.NewIDProvider()
	clients := make([]*client.RecordingClient, 2)
	for i := range clients {
		clients[i], err = client.NewRecordingClient([]string{listener.Addr().String()}, ids, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = clients[i].Close() })
	}
	story := &story{ctx: ctx, writer: clients[0], second: clients[0], mod: map[string]int64{}, outages: outages}
	story.use(p)
	// etcd is not stopped here. A step is refused if the watch was not up to date when it was taken.
	story.stopEtcd = func(_ context.Context, what string) error {
		if story.watch.change < story.last || story.watch.progress < story.last {
			return fmt.Errorf("%q when the watch had the change at %d and progress at %d, want %d", what,
				story.watch.change, story.watch.progress, story.last)
		}
		return nil
	}
	err = story.traffic(clients[1])
	var seen []int64
	for _, watch := range clients[1].Report().Watch {
		for _, response := range watch.Responses {
			for _, event := range response.Events {
				seen = append(seen, event.Revision)
			}
		}
	}
	return story, seen, err
}

func planned(t *testing.T, row int) plan {
	t.Helper()
	args := fmt.Sprintf("-row %d -variant clean", row)
	if row < 0 {
		args = fmt.Sprintf("-cluster-row %d -variant clean", -row)
	}
	p, err := planFrom(args)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Issue 75: etcd could put several changes into one message if the writes start before it has the watch.
func TestNothingIsWrittenBeforeEtcdHasTheWatch(t *testing.T) {
	s := &standIn{silent: true}
	_, _, err := against(t, s, 4)
	if err == nil || !strings.Contains(err.Error(), "never caught up with revision 1") {
		t.Errorf("got %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writes != 0 {
		t.Errorf("%d writes were sent before the first progress message", s.writes)
	}
}

// Row 4: "up to date" overtakes the held create. The run must go on until the watch has it.
func TestTheRunWaitsForAChangeThatProgressOvertook(t *testing.T) {
	story, seen, err := against(t, &standIn{hold: ghost}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(seen, story.mod[ghost]) || !slices.Contains(seen, story.last) {
		t.Errorf("the watch was given %v, want the create of ghost at %d and the last write at %d",
			seen, story.mod[ghost], story.last)
	}
}

func TestTrafficFailsWhenAStepOfLabEtcdWasNotTaken(t *testing.T) {
	_, _, err := against(t, &standIn{}, 4, "copy")
	if err == nil || !strings.Contains(err.Error(), "0 of the steps") {
		t.Errorf("got %v", err)
	}
}

// Row 7: the watch must have every change, and progress up to it, before etcd is stopped, both times.
func TestEtcdIsStoppedOnlyWhenTheWatchHasEverything(t *testing.T) {
	story, _, err := against(t, &standIn{}, 7, "copy", "put-back now")
	if err != nil || story.taken != 2 {
		t.Errorf("%d steps taken, %v", story.taken, err)
	}
}
