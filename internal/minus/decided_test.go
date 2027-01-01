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
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The PRD: late means that message and everything behind it. A list comes in parts, and the flag
// holds the first one only.
func TestLaterPartsWaitBehindAHeldOne(t *testing.T) {
	var parts [][]byte
	for i := range 3 {
		parts = append(parts, marshal(t, &pb.RangeStreamResponse{RangeResponse: &pb.RangeResponse{Count: int64(i + 1)}}))
	}
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){streamMethod: always(nil, parts...)}}
	seen := 0
	p, _ := start2(t, etcd.start(t), onAnswer(func(now time.Time, _ []byte, _ error) (breaks.Verdict, error) {
		if seen++; seen == 1 {
			return breaks.Verdict{Until: now.Add(hold)}, nil
		}
		return breaks.Verdict{}, nil
	}))
	got, end := receive(call(context.Background(), t, p.addr, streamMethod, rangeRequest(t)))
	if end != io.EOF || !slices.EqualFunc(got, parts, slices.Equal) {
		t.Fatalf("got %x and %v, want the parts in etcd's order", got, end)
	}
	messages, _ := lines(p.finished(t), 1)
	first := lineOf(messages, 1)
	for pos := 2; pos <= 3; pos++ {
		if m := lineOf(messages, pos); m.TOut < first.TOut || m.Did != record.DidNothing {
			t.Errorf("part %d behind the held one: %+v, the held one: %+v", pos, m, first)
		}
	}
}

// The flag may give the request back as it came. The log must not say it was altered.
func TestSaysOnlyHeldWhenTheFlagGivesTheSameBytesBack(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: always(nil)}}
	p, _ := start2(t, etcd.start(t), onRequest(func(now time.Time, got []byte) (breaks.Verdict, error) {
		return breaks.Verdict{Bytes: slices.Clone(got), Until: now.Add(hold)}, nil
	}))
	receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
	messages, _ := lines(p.finished(t), 1)
	if m := requestLine(messages); m.Did != record.DidHeld || m.HashIn != m.HashOut {
		t.Errorf("the line says %+v", m)
	}
}

// What the log says follows from the verdict, not from how much of the wait is left when minus
// gets to it. The decision here takes longer than the hold it asks for.
func TestSaysHeldWhenTheWaitIsOverBeforeItIsSeen(t *testing.T) {
	late := func(now time.Time) breaks.Verdict {
		time.Sleep(2 * time.Millisecond)
		return breaks.Verdict{Until: now.Add(time.Millisecond)}
	}
	t.Run("a request", func(t *testing.T) {
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: always(nil)}}
		p, _ := start2(t, etcd.start(t), onRequest(func(now time.Time, _ []byte) (breaks.Verdict, error) {
			return late(now), nil
		}))
		receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
		messages, _ := lines(p.finished(t), 1)
		if m := requestLine(messages); m.Did != record.DidHeld {
			t.Errorf("the line says %+v", m)
		}
	})
	t.Run("an answer", func(t *testing.T) {
		page := marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 4}, Count: 1})
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: always(nil, page)}}
		p, _ := start2(t, etcd.start(t), onBoth2(late))
		receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
		messages, _ := lines(p.finished(t), 1)
		if m := lineOf(messages, 1); m.Did != record.DidHeld {
			t.Errorf("the line says %+v", m)
		}
	})
	t.Run("an answer to what was asked instead", func(t *testing.T) {
		page := marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 4}, Count: 1})
		newest := marshal(t, &pb.RangeRequest{Key: []byte("newest")})
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			rangeMethod: func(got []byte) ([][]byte, error) {
				if slices.Equal(got, newest) {
					return [][]byte{page}, nil
				}
				return nil, rpctypes.ErrGRPCCompacted
			}}}
		// What is asked instead must be over within the limit, on the clock. So a roomy one.
		p, _ := startWith(t, Options{Etcd: etcd.start(t), limit: roomy, Break: onBoth2(func(now time.Time) breaks.Verdict {
			v := late(now)
			v.Instead = &breaks.Ask{Method: rangeMethod, Request: newest}
			return v
		})})
		receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
		messages, _ := lines(p.finished(t), 1)
		if m := lineOf(messages, 1); m.Did != record.DidHeld {
			t.Errorf("the line says %+v", m)
		}
	})
}

// created is what tells a create from an update, and a delete has none.
func TestLogsWhenEachKeyOfAChangeWasCreated(t *testing.T) {
	updated := change(mvccpb.Event_PUT, ghost, 7)
	updated.Kv.CreateRevision = 3
	p, _ := start2(t, answers(t, nil, response(t, updated, change(mvccpb.Event_DELETE, keep, 8))), &breaks.Break{})
	receive(call(context.Background(), t, p.addr, rawWatch, nil))
	messages, _ := lines(p.finished(t), 1)
	m := lineOf(messages, 1)
	want := record.Events{
		{Type: record.EventPut, Key: ghost, Revision: 7, Created: record.Number{Set: true, N: 3}},
		{Type: record.EventDelete, Key: keep, Revision: 8, Created: record.Number{Set: true}},
	}
	if m.WatchResponse == nil || !slices.Equal(m.EventsIn, want) || !slices.Equal(m.EventsOut, want) {
		t.Errorf("the line says %+v %+v, want %+v", m, m.WatchResponse, want)
	}
}

// kine names the create in the event of a delete, etcd does not. The log says 0 in both cases, and
// the client gets the bytes as they came. As from kine, one answer holds several events and each
// has a prev_kv that names the create.
func TestLogsNoCreateForADeleteThatNamesOne(t *testing.T) {
	updated := change(mvccpb.Event_PUT, ghost, 7)
	updated.Kv.CreateRevision = 3
	updated.PrevKv = &mvccpb.KeyValue{Key: []byte(ghost), CreateRevision: 3, ModRevision: 5}
	removed := change(mvccpb.Event_DELETE, keep, 8)
	removed.Kv.CreateRevision = 3
	removed.PrevKv = &mvccpb.KeyValue{Key: []byte(keep), CreateRevision: 3, ModRevision: 6}
	sent := response(t, updated, removed)
	p, _ := start2(t, answers(t, nil, sent), &breaks.Break{})
	got, _ := receive(call(context.Background(), t, p.addr, rawWatch, nil))
	if len(got) != 1 || !slices.Equal(got[0], sent) {
		t.Errorf("the client got %x, want the bytes as they came: %x", got, sent)
	}
	messages, _ := lines(p.finished(t), 1)
	m := lineOf(messages, 1)
	want := record.Events{
		{Type: record.EventPut, Key: ghost, Revision: 7, Created: record.Number{Set: true, N: 3}},
		{Type: record.EventDelete, Key: keep, Revision: 8, Created: record.Number{Set: true}},
	}
	if m.WatchResponse == nil || !slices.Equal(m.EventsIn, want) || !slices.Equal(m.EventsOut, want) {
		t.Errorf("the line says %+v %+v, want %+v", m, m.WatchResponse, want)
	}
	if m.HashIn != hash(sent) || m.HashOut != hash(sent) {
		t.Errorf("the hashes are %s and %s, want %s of the bytes as they came", m.HashIn, m.HashOut, hash(sent))
	}
}

// ended closes its channel when minus learns that its call to etcd for this method is over.
func ended(method string) (grpc.DialOption, <-chan struct{}) {
	reached := make(chan struct{})
	var once sync.Once
	return grpc.WithStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, conn *grpc.ClientConn,
		called string, streamer grpc.Streamer, options ...grpc.CallOption) (grpc.ClientStream, error) {
		s, err := streamer(ctx, desc, conn, called, options...)
		if called != method {
			return s, err
		}
		return failed{s, func() { once.Do(func() { close(reached) }) }}, err
	}), reached
}

type failed struct {
	grpc.ClientStream
	note func()
}

func (f failed) RecvMsg(m any) error {
	err := f.ClientStream.RecvMsg(m)
	if err != nil {
		f.note()
	}
	return err
}

// A client that leaves must not leave etcd with half of what the flag does.
func TestAnOwnCallGoesOnWhenTheClientLeaves(t *testing.T) {
	asked, release := make(chan struct{}), make(chan struct{})
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		rangeMethod: always(nil),
		deleteMethod: func([]byte) ([][]byte, error) {
			close(asked)
			<-release
			return [][]byte{marshal(t, &pb.DeleteRangeResponse{Header: &pb.ResponseHeader{Revision: 5}, Deleted: 1})}, nil
		}}}
	tap, over := ended(rangeMethod)
	p, _ := startWith(t, Options{Etcd: etcd.start(t), limit: roomy, dial: []grpc.DialOption{tap},
		Break: onSent(breaks.Verdict{First: []breaks.Ask{{Method: deleteMethod,
			Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")})}}})})
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	call(ctx, t, p.addr, rangeMethod, rangeRequest(t))
	await(t, asked)
	leave()
	await(t, over) // the context of the client's call is done
	close(release)
	p.awaitClose(t)
	messages, closed := lines(p.finished(t), 2)
	if len(messages) != 2 || closed.Status != "OK" {
		t.Errorf("the own call: %+v, close %+v", messages, closed)
	}
}

// A client that left is not etcd refusing, so the flag is not told of it.
func TestAClientThatLeftIsNotARefusal(t *testing.T) {
	got := make(chan struct{})
	quiet := serve(t, standIn(func(_ any, s grpc.ServerStream) error {
		close(got)
		<-s.Context().Done()
		return nil
	}))
	told := make(chan error, 1)
	p, _ := start2(t, quiet, onAnswer(func(_ time.Time, _ []byte, refused error) (breaks.Verdict, error) {
		told <- refused
		return breaks.Verdict{}, nil
	}))
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	call(ctx, t, p.addr, rangeMethod, rangeRequest(t))
	await(t, got)
	leave()
	p.awaitClose(t)
	p.finished(t)
	if len(told) != 0 {
		t.Errorf("the flag was told of a refusal: %v", <-told)
	}
}

// What is asked first of a refusal reaches etcd, and the log says how etcd answered it, also when
// that is a refusal too.
func TestAsksFirstAlsoBeforeARefusal(t *testing.T) {
	for _, c := range []struct {
		refusal   error
		status    string
		compacted bool
	}{{rpctypes.ErrGRPCEmptyKey, "InvalidArgument", false}, {rpctypes.ErrGRPCCompacted, "OutOfRange", true}} {
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			rangeMethod: always(rpctypes.ErrGRPCCompacted), deleteMethod: always(c.refusal)}}
		own := breaks.Ask{Method: deleteMethod, Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")}),
			Check: func([][]byte, error) error { return nil }}
		p, _ := startWith(t, Options{Etcd: etcd.start(t), limit: roomy,
			Break: onBoth(breaks.Verdict{First: []breaks.Ask{own}})})
		receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
		log := p.finished(t)
		if asked := etcd.requests(); len(asked) != 2 || asked[1].method != deleteMethod {
			t.Fatalf("etcd got %+v", asked)
		}
		_, closed := lines(log, 2)
		if e := closed.Ending; closed.Status != c.status || e == nil || e.StatusIn != c.status || e.Compacted != c.compacted {
			t.Errorf("close of the own call: %+v %+v, want %s", closed, e, c.status)
		}
	}
}

// The trailer of a refusal belongs to the refusal. It is not passed on with what replaced it.
func TestAnAnswerInPlaceOfARefusalHasNoTrailerOfTheRefusal(t *testing.T) {
	etcd := serve(t, standIn(func(_ any, s grpc.ServerStream) error {
		// etcd reads a request before it refuses it. Without this the whole call could be over
		// before the client sends its request, and gRPC answers that send with EOF.
		var request []byte
		if err := s.RecvMsg(&request); err != nil {
			return err
		}
		if method, _ := grpc.MethodFromServerStream(s); method == rangeMethod {
			s.SetTrailer(metadata.Pairs("of-the-refusal", "yes"))
			return rpctypes.ErrGRPCCompacted
		}
		return nil
	}))
	p, _ := startWith(t, Options{Etcd: etcd, limit: roomy, Break: onBoth(breaks.Verdict{
		Instead: &breaks.Ask{Method: deleteMethod, Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")})}})})
	s := call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t))
	if _, end := receive(s); end != io.EOF {
		t.Fatalf("got %v", end)
	}
	if trailer := s.Trailer(); len(trailer.Get("of-the-refusal")) != 0 {
		t.Errorf("trailer: %v", trailer)
	}
}

// takes notes what the client is sent.
type takes struct {
	quietClient
	got *[]string
}

func (c takes) SendMsg(m any) error {
	*c.got = append(*c.got, string(*m.(*[]byte)))
	return nil
}

// An answer that is due earlier goes first also when it is still in the queue.
func TestAnAnswerInTheQueueThatIsDueEarlierGoesFirst(t *testing.T) {
	p, _ := bare(t)
	came := time.Now().Add(-time.Minute)
	held := p.messages.received(1, responseSide, 1, came, []byte("held"))
	held.at = came.Add(2 * time.Millisecond)
	queue := make(chan message, 2)
	queue <- held
	queue <- p.messages.received(1, responseSide, 2, came.Add(time.Millisecond), []byte("earlier"))
	close(queue)
	var got []string
	if err := (&stream{proxy: p, client: takes{got: &got}}).answersToClient(queue); err != nil {
		t.Fatal(err)
	}
	if want := []string{"earlier", "held"}; !slices.Equal(got, want) {
		t.Errorf("the client got %q, want %q", got, want)
	}
}
