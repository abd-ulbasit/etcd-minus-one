package minus

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Rows 6 and 8 with the flags of package breaks, through the proxy, with a scripted etcd. Times
// are only bounded from below: a machine that pauses must not fail these.

// The keys of row 6: one is created and deleted again, the other only goes on.
const other = "/registry/configmaps/default/keep"

func put(key string, created, revision int64) *mvccpb.Event {
	return &mvccpb.Event{Kv: &mvccpb.KeyValue{Key: []byte(key), CreateRevision: created, ModRevision: revision}}
}

func watched(t *testing.T, events ...*mvccpb.Event) []byte {
	return marshal(t, &pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 9}, WatchId: 1, Events: events})
}

func create(t *testing.T) []byte {
	return marshal(t, &pb.TxnRequest{
		Compare: []*pb.Compare{{Target: pb.Compare_MOD, Key: []byte(ghost),
			TargetUnion: &pb.Compare_ModRevision{}}},
		Success: []*pb.RequestOp{{Request: &pb.RequestOp_RequestPut{
			RequestPut: &pb.PutRequest{Key: []byte(ghost), Value: []byte("secret")}}}}})
}

func removed(t *testing.T, keys int64) []byte {
	return marshal(t, &pb.DeleteRangeResponse{Header: &pb.ResponseHeader{Revision: 5}, Deleted: keys,
		PrevKvs: []*mvccpb.KeyValue{{Key: []byte(ghost), ModRevision: 4}}}) // accepted says 4
}

func losing(late time.Duration) *breaks.Break {
	return breaks.New(breaks.Flag{Name: record.FlagLoseWrite, Type: "CREATE", Key: ghost, Late: late})
}

// waitFor returns once minus has got these bytes from etcd.
func waitFor(mu *sync.Mutex, heard *[][]byte, want []byte) {
	for ; ; time.Sleep(time.Millisecond) {
		mu.Lock()
		got := slices.ContainsFunc(*heard, func(b []byte) bool { return bytes.Equal(b, want) })
		mu.Unlock()
		if got {
			return
		}
	}
}

// The first watch is sent the create before etcd's answer to it is at minus, together with another
// key. The second is opened afterwards, from an older revision.
func TestLosesTheWriteForAWatchBeforeAndAfterTheAnswer(t *testing.T) {
	early := watched(t, put(other, 1, 3), put(ghost, 4, 4))
	gone := &mvccpb.Event{Type: mvccpb.Event_DELETE, Kv: &mvccpb.KeyValue{Key: []byte(ghost), ModRevision: 5}}
	history := watched(t, put(ghost, 4, 4), gone, put(other, 1, 6))
	release, asked, watches := make(chan struct{}), make(chan struct{}), 0
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		txnMethod:    func([]byte) ([][]byte, error) { close(asked); <-release; return [][]byte{accepted(t)}, nil },
		deleteMethod: always(nil, removed(t, 1)),
		rawWatch: func([]byte) ([][]byte, error) {
			if watches++; watches == 1 {
				return [][]byte{early}, nil
			}
			return [][]byte{history}, nil
		}}}
	var mu sync.Mutex
	var heard [][]byte
	p, _ := startWith(t, Options{Etcd: etcd.start(t), Break: losing(0), limit: roomy,
		dial: []grpc.DialOption{listen(&mu, &heard)}})
	confirmed := call(context.Background(), t, p.addr, txnMethod, create(t))
	<-asked
	before := call(context.Background(), t, p.addr, rawWatch, nil)
	waitFor(&mu, &heard, early)
	close(release)
	if got, end := receive(confirmed); end != io.EOF || !slices.EqualFunc(got, [][]byte{accepted(t)}, slices.Equal) {
		t.Fatalf("the create: %x %v", got, end)
	}
	for name, c := range map[string]struct {
		stream grpc.ClientStream
		want   []byte
	}{
		"before": {before, watched(t, put(other, 1, 3))},
		"after":  {call(context.Background(), t, p.addr, rawWatch, nil), watched(t, put(other, 1, 6))},
	} {
		if got, end := receive(c.stream); end != io.EOF || !slices.EqualFunc(got, [][]byte{c.want}, slices.Equal) {
			t.Errorf("the watch %s the answer got %x and %v", name, got, end)
		}
	}
	log := p.finished(t)
	want := marshal(t, &pb.DeleteRangeRequest{Key: []byte(ghost), PrevKv: true})
	if got := sent(etcd, deleteMethod); !slices.EqualFunc(got, [][]byte{want}, slices.Equal) {
		t.Errorf("etcd was asked to delete %x", got)
	}
	checkOwnDelete(t, log)
}

// checkOwnDelete wants the one call of minus to be for the client's create, which is stream 1, and
// over before the client was told.
func checkOwnDelete(t *testing.T, log record.Log) {
	t.Helper()
	var own []record.Open
	for _, line := range log.Lines {
		if o, is := line.(record.Open); is && o.For != 0 {
			own = append(own, o)
		}
	}
	if len(own) != 1 || own[0].For != 1 || own[0].Method != deleteMethod {
		t.Fatalf("the calls of minus: %+v", own)
	}
	confirmed, _ := lines(log, 1)
	asked, _ := lines(log, own[0].Stream)
	if lineOf(confirmed, 1).TOut < lineOf(asked, 1).TOut {
		t.Error("the client was told before the key was deleted")
	}
	for _, m := range touched(log) {
		if m.Did != record.DidHid {
			t.Errorf("another mark than hid: %+v", m)
		}
	}
}

func TestTheTwinOfLoseWriteHoldsTheConfirmationOnly(t *testing.T) {
	seen := watched(t, put(ghost, 4, 4))
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		txnMethod: always(nil, accepted(t)), rawWatch: always(nil, seen)}}
	p := startFlag(t, etcd, losing(hold))
	p.do(t, txnMethod, create(t))
	if got, end := receive(call(context.Background(), t, p.addr, rawWatch, nil)); end != io.EOF ||
		!slices.EqualFunc(got, [][]byte{seen}, slices.Equal) {
		t.Errorf("the watch got %x and %v", got, end)
	}
	m := touched(p.finished(t))
	if len(m) != 1 || m[0].Did != record.DidHeld || m[0].Dir != record.DirResponse || m[0].Stream != 1 ||
		m[0].TOut-m[0].TIn < hold.Microseconds() || len(sent(etcd, deleteMethod)) != 0 {
		t.Errorf("the log says %+v", m)
	}
}

func startFlag(t *testing.T, etcd *script, b *breaks.Break) *logged {
	t.Helper()
	p, _ := startWith(t, Options{Etcd: etcd.start(t), Break: b, limit: roomy})
	return p
}

// A delete that removed nothing means the run is not what its flag says, so minus stops.
func TestStopsWhenItsDeleteRemovesNothing(t *testing.T) {
	if os.Getenv("MINUS_NOTHING") != "" {
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			txnMethod: always(nil, accepted(t)), deleteMethod: always(nil, removed(t, 0))}}
		startFlag(t, etcd, losing(0)).do(t, txnMethod, create(t))
		return
	}
	wantStop(t, "MINUS_NOTHING", "^TestStopsWhenItsDeleteRemovesNothing$", "it removed 0 keys")
}

// A create that the client gives up on: minus hears no more of it, and etcd may or may not have
// made the key. So nobody knows what to hide, and minus stops at the next change of the key.
func TestStopsAtAChangeAfterAGivenUpCreate(t *testing.T) {
	if os.Getenv("MINUS_GIVEN_UP") != "" {
		arrived, never := make(chan struct{}), make(chan struct{})
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			txnMethod: func([]byte) ([][]byte, error) { close(arrived); <-never; return nil, nil },
			rawWatch:  always(nil, watched(t, put(ghost, 4, 4)))}}
		p := startFlag(t, etcd, losing(0))
		t.Cleanup(func() { close(never) })
		ctx, cancel := context.WithCancel(context.Background())
		given := call(ctx, t, p.addr, txnMethod, create(t))
		<-arrived
		cancel()
		receive(given)
		receive(call(context.Background(), t, p.addr, rawWatch, nil))
		return
	}
	wantStop(t, "MINUS_GIVEN_UP", "^TestStopsAtAChangeAfterAGivenUpCreate$", "the client gave up on")
}

const configmaps = "/registry/configmaps/"

func compacting(late time.Duration) *breaks.Break {
	return breaks.New(breaks.Flag{Name: record.FlagAnswerCompacted, Key: configmaps, Late: late})
}

// compacted is an etcd that has the history from nowhere: revision 2 is gone and 8 not there yet.
func compacted(t *testing.T, page []byte) *script {
	read := func(got []byte) ([][]byte, error) {
		var r pb.RangeRequest
		if err := proto.Unmarshal(got, &r); err != nil {
			t.Error(err)
		}
		switch r.Revision {
		case 2:
			return nil, rpctypes.ErrGRPCCompacted
		case 8:
			return nil, rpctypes.ErrGRPCFutureRev
		}
		return [][]byte{page}, nil
	}
	return &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: read, streamMethod: read}}
}

func pageAt(t *testing.T, revision int64) []byte {
	return marshal(t, &pb.RangeRequest{Key: []byte(configmaps), RangeEnd: []byte("/registry/configmaps0"),
		Revision: revision, Limit: 1})
}

func TestAnswersEveryRefusalWithNewerData(t *testing.T) {
	page := marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: 9}, Count: 1})
	etcd := compacted(t, page)
	p := startFlag(t, etcd, compacting(0))
	for _, method := range []string{rangeMethod, streamMethod, rangeMethod} {
		got, end := receive(call(context.Background(), t, p.addr, method, pageAt(t, 2)))
		if end != io.EOF || !slices.EqualFunc(got, [][]byte{page}, slices.Equal) {
			t.Errorf("%s: got %x and %v", method, got, end)
		}
	}
	if _, end := receive(call(context.Background(), t, p.addr, rangeMethod, pageAt(t, 8))); status.Code(end) != codes.OutOfRange {
		t.Errorf("a revision to come: %v", end)
	}
	// Each refused read and its own request, and then the read of a revision to come, once.
	old, newest := pageAt(t, 2), pageAt(t, 0)
	if got := sent(etcd, rangeMethod); !slices.EqualFunc(got, [][]byte{old, newest, old, newest, pageAt(t, 8)}, slices.Equal) {
		t.Errorf("etcd got %x", got)
	}
	log := p.finished(t)
	var made []int
	for _, line := range log.Lines {
		if o, is := line.(record.Open); is && o.For != 0 {
			made = append(made, o.For)
		}
	}
	if !slices.Equal(made, []int{1, 3, 5}) {
		t.Errorf("the calls of minus were made for %v", made)
	}
}

func TestTheTwinOfAnswerCompactedHoldsTheRefusal(t *testing.T) {
	etcd := compacted(t, nil)
	p := startFlag(t, etcd, compacting(hold))
	for range 2 {
		if _, end := receive(call(context.Background(), t, p.addr, rangeMethod, pageAt(t, 2))); status.Code(end) != codes.OutOfRange {
			t.Errorf("got %v", end)
		}
	}
	log := p.finished(t)
	for _, stream := range []int{1, 2} {
		_, closed := lines(log, stream)
		e := closed.Ending
		if e.Did != record.DidHeld || !e.Compacted || closed.T-e.TIn < hold.Microseconds() {
			t.Errorf("close of stream %d: %+v %+v", stream, closed, e)
		}
	}
	if got := sent(etcd, rangeMethod); len(got) != 2 {
		t.Errorf("etcd got %d reads", len(got))
	}
}
