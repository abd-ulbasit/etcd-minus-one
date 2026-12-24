package minus

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fakeetcd"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// watches is a break made up by a test that decides about watches.
func watches(step func() breaks.Step) *breaks.Break { return &breaks.Break{Watch: step} }

// heard notes the answers as they come from etcd, before minus has decided anything.
type heard struct {
	grpc.ClientStream
	mu    *sync.Mutex
	bytes *[][]byte
}

func (h heard) RecvMsg(m any) error {
	err := h.ClientStream.RecvMsg(m)
	if err == nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		*h.bytes = append(*h.bytes, *m.(*[]byte))
	}
	return err
}

func listen(mu *sync.Mutex, into *[][]byte) grpc.DialOption {
	return grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, conn *grpc.ClientConn,
		method string, streamer grpc.Streamer, options ...grpc.CallOption) (grpc.ClientStream, error) {
		s, err := streamer(ctx, desc, conn, method, options...)
		return heard{s, mu, into}, err
	})
}

const shuffleHold = 2 * time.Second

// shuffle swaps the change of "a" with the change of "b", doubles "d", holds "h" and lets what
// comes after it overtake.
func shuffle() breaks.Step {
	pos, keptAt := 0, 0
	var keptBytes []byte
	return func(now time.Time, response []byte) ([]breaks.Out, error) {
		pos++
		var decoded pb.WatchResponse
		if err := proto.Unmarshal(response, &decoded); err != nil {
			return nil, err
		}
		key := ""
		if len(decoded.Events) > 0 {
			key = string(decoded.Events[0].Kv.Key)
		}
		now1 := breaks.Out{Bytes: response, At: now}
		switch key {
		case "a":
			keptAt, keptBytes = pos, response
			return []breaks.Out{{Keep: true}}, nil
		case "b":
			return []breaks.Out{now1, {Bytes: keptBytes, At: now, Did: record.DidSwapped, Pos: keptAt}}, nil
		case "d":
			again, err := proto.Marshal(&pb.WatchResponse{Events: decoded.Events})
			now1.Bytes, now1.Did = append(slices.Clone(response), again...), record.DidDoubled
			return []breaks.Out{now1}, err
		case "h":
			return []breaks.Out{{Bytes: response, At: now.Add(shuffleHold), Did: record.DidHeld}}, nil
		case "o":
			now1.Did = record.DidOvertook
		}
		return []breaks.Out{now1}, nil
	}
}

// The scripted etcd sends a, between, b, d, h, o. Both ends are held against the log.
func TestSwapsDoublesHoldsAndOvertakes(t *testing.T) {
	etcd := fakeetcd.Start(t)
	var mu sync.Mutex
	var in [][]byte
	p, _ := startWith(t, Options{Etcd: etcd.Addr(), Break: watches(shuffle), limit: roomy,
		dial: []grpc.DialOption{listen(&mu, &in)}})
	create := marshal(t, &pb.WatchRequest{RequestUnion: &pb.WatchRequest_CreateRequest{
		CreateRequest: &pb.WatchCreateRequest{Key: []byte("a"), RangeEnd: []byte("z")}}})
	s := call(context.Background(), t, p.addr, rawWatch, create)
	var out [][]byte
	read := func() {
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	read() // the watch is created
	for _, key := range []string{"a", "c", "b", "d", "h", "o"} {
		etcd.Write("PUT", key)
		etcd.Send(key)
	}
	for range 6 {
		read()
	}
	messages, _ := lines(p.finished(t), 1)
	mu.Lock()
	defer mu.Unlock()
	checkBothEnds(t, messages, in, out)
	skipIfPaused(t, messages)
	var keys []string
	for _, m := range out[1:] {
		var r pb.WatchResponse
		if err := proto.Unmarshal(m, &r); err != nil {
			t.Fatal(err)
		}
		for _, e := range r.Events {
			keys = append(keys, string(e.Kv.Key))
		}
	}
	// c came between a and b and was not kept, so it stays ahead.
	if want := []string{"c", "b", "a", "d", "d", "o", "h"}; !slices.Equal(keys, want) {
		t.Errorf("the client got %q, want %q", keys, want)
	}
	checkDids(t, messages, map[int]string{2: record.DidSwapped, 5: record.DidDoubled, 6: record.DidHeld, 7: record.DidOvertook})
}

// skipIfPaused gives up when the last answer came after the held one was due: then nothing could
// overtake it, and the order would say nothing about minus.
func skipIfPaused(t *testing.T, messages []record.Message) {
	t.Helper()
	at := map[int]record.Message{}
	for _, m := range messages {
		if m.Dir == record.DirResponse {
			at[m.Pos] = m
		}
	}
	if at[7].TIn-at[6].TIn >= shuffleHold.Microseconds() {
		t.Skip("not tested: the machine paused, and the held change was due before the last answer came")
	}
}

// checkBothEnds holds every response line against what left etcd and what reached the client.
func checkBothEnds(t *testing.T, messages []record.Message, in, out [][]byte) {
	t.Helper()
	var left []record.Message
	for _, m := range messages {
		if m.Dir != record.DirResponse {
			continue
		}
		if m.HashIn != sum(in[m.Pos-1]) {
			t.Errorf("pos %d: hash_in is not what etcd sent", m.Pos)
		}
		if m.TOut != 0 {
			left = append(left, m)
		}
	}
	slices.SortStableFunc(left, func(a, b record.Message) int { return int(a.TOut - b.TOut) })
	if len(left) != len(out) {
		t.Fatalf("the log says %d answers left, the client got %d", len(left), len(out))
	}
	for i, m := range left {
		if m.HashOut != sum(out[i]) {
			t.Errorf("answer %d to the client is not what the log says of pos %d", i+1, m.Pos)
		}
		if (m.Did == record.DidDoubled) != (m.HashIn != m.HashOut) {
			t.Errorf("pos %d: did %q with other bytes %v", m.Pos, m.Did, m.HashIn != m.HashOut)
		}
		if m.Did == record.DidHeld && m.TOut <= m.TIn {
			t.Errorf("pos %d: held and left at once", m.Pos)
		}
		if m.Did == record.DidDoubled && len(m.EventsOut) != 2*len(m.EventsIn) {
			t.Errorf("pos %d: events %+v", m.Pos, m.WatchResponse)
		}
		if len(m.EventsIn) > 0 && m.EventsIn[0].Created != (record.Number{Set: true, N: m.EventsIn[0].Revision}) {
			t.Errorf("pos %d: created %+v", m.Pos, m.EventsIn[0])
		}
	}
}

func checkDids(t *testing.T, messages []record.Message, want map[int]string) {
	t.Helper()
	for _, m := range messages {
		if m.Dir == record.DirResponse && m.Did != want[m.Pos] {
			t.Errorf("pos %d: did %q, want %q", m.Pos, m.Did, want[m.Pos])
		}
	}
}

// keepAll keeps every answer back for good.
func keepAll() breaks.Step {
	return func(time.Time, []byte) ([]breaks.Out, error) { return []breaks.Out{{Keep: true}}, nil }
}

// When the stream is over while an answer is kept, its line says that it never left.
func TestAnAnswerStillKeptAtTheEndIsLoggedAsNeverSent(t *testing.T) {
	sent := [][]byte{response(t), response(t)}
	// The log is of format 2, so each put needs the revision at which its key was made.
	p, _ := startWith(t, Options{Etcd: answers(t, nil, sent...), Break: watches(keepAll), limit: roomy})
	got, end := receive(call(context.Background(), t, p.addr, rawWatch, nil))
	if len(got) != 0 || end != io.EOF {
		t.Fatalf("got %x and %v", got, end)
	}
	messages, _ := lines(p.finished(t), 1)
	kept := 0
	for _, m := range messages {
		if m.Dir == record.DirResponse {
			kept++
			if m.TOut != 0 || m.HashOut != "" || m.Did != record.DidHeld || m.Pos != kept {
				t.Errorf("the line of a kept answer: %+v", m)
			}
		}
	}
	if kept != 2 {
		t.Errorf("%d lines for 2 answers", kept)
	}
}

// A released answer that the flag says nothing about did wait, so its line says held.
func TestAReleasedAnswerIsNeverLoggedAsUntouched(t *testing.T) {
	sent := [][]byte{response(t), response(t, change(mvccpb.Event_DELETE, keep, 3))}
	p, _ := startWith(t, Options{Etcd: answers(t, nil, sent...), limit: roomy, Break: watches(func() breaks.Step {
		pos := 0
		return func(now time.Time, got []byte) ([]breaks.Out, error) {
			if pos++; pos == 1 {
				return []breaks.Out{{Keep: true}}, nil
			}
			return []breaks.Out{{At: now, Pos: 1}, {At: now}}, nil
		}
	})})
	got, end := receive(call(context.Background(), t, p.addr, rawWatch, nil))
	if end != io.EOF || !slices.EqualFunc(got, sent, slices.Equal) {
		t.Fatalf("got %x and %v", got, end)
	}
	messages, _ := lines(p.finished(t), 1)
	checkDids(t, messages, map[int]string{1: record.DidHeld})
}
