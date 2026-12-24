package minus

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	rangeMethod  = "/etcdserverpb.KV/Range"
	streamMethod = "/etcdserverpb.KV/RangeStream"
	txnMethod    = "/etcdserverpb.KV/Txn"
	deleteMethod = "/etcdserverpb.KV/DeleteRange"
)

// start2 builds a proxy with a break made up by the test and a log of format 2.
func start2(t *testing.T, etcd string, b *breaks.Break, dial ...grpc.DialOption) (*logged, *syncBuffer) {
	t.Helper()
	return startWith(t, Options{Etcd: etcd, Break: b, dial: dial})
}

// roomy is a limit no test meets, for those in which a machine that pauses for HoldLimit must
// not end the program.
const roomy = 2 * time.Hour

// startWith is start2 for a test that sets more of the options.
func startWith(t *testing.T, o Options) (*logged, *syncBuffer) {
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
	requests := &syncBuffer{}
	o.Requests, o.Log, o.Format2 = requests, p.writer, true
	p.server, err = New(o)
	if err != nil {
		t.Fatal(err)
	}
	p.addr = serve(t, p.server)
	return p, requests
}

func marshal(t testing.TB, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// asked1 is a request that reached the stand-in.
type asked1 struct {
	method string
	bytes  []byte
}

// script is a stand-in etcd: it notes each request and replies as told for its method.
type script struct {
	mu      sync.Mutex
	got     []asked1
	replies map[string]func(request []byte) (answers [][]byte, end error)
}

func (s *script) start(t *testing.T) string {
	return serve(t, standIn(func(_ any, stream grpc.ServerStream) error {
		method, _ := grpc.MethodFromServerStream(stream)
		var request []byte
		if err := stream.RecvMsg(&request); err != nil {
			return err
		}
		s.mu.Lock()
		s.got = append(s.got, asked1{method, request})
		s.mu.Unlock()
		answers, end := s.replies[method](request)
		for _, a := range answers {
			if err := stream.SendMsg(&a); err != nil {
				return err
			}
		}
		return end
	}))
}

func (s *script) requests() []asked1 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

func always(end error, answers ...[]byte) func([]byte) ([][]byte, error) {
	return func([]byte) ([][]byte, error) { return answers, end }
}

// onRequest and onAnswer are breaks that decide one side of every call.
func onRequest(f func(time.Time, []byte) (breaks.Verdict, error)) *breaks.Break {
	return &breaks.Break{Call: func(string) breaks.Call { return breaks.Call{Request: f} }}
}

func onAnswer(f func(time.Time, []byte, error) (breaks.Verdict, error)) *breaks.Break {
	return &breaks.Break{Call: func(string) breaks.Call { return breaks.Call{Answer: f} }}
}

// update is a Txn as the API server writes one: put if the revision is still the one read.
func update(t *testing.T, condition bool) []byte {
	t.Helper()
	txn := &pb.TxnRequest{Success: []*pb.RequestOp{{Request: &pb.RequestOp_RequestPut{
		RequestPut: &pb.PutRequest{Key: []byte(ghost), Value: []byte("secret")}}}}}
	if condition {
		txn.Compare = []*pb.Compare{{Target: pb.Compare_MOD, Key: []byte(ghost),
			TargetUnion: &pb.Compare_ModRevision{ModRevision: 3}}}
	}
	return marshal(t, txn)
}

func accepted(t *testing.T) []byte {
	return marshal(t, &pb.TxnResponse{Header: &pb.ResponseHeader{Revision: 4}, Succeeded: true})
}

// lines are the message lines and close lines of one stream.
func lines(log record.Log, stream int) (messages []record.Message, closed record.Close) {
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Message:
			if l.Stream == stream {
				messages = append(messages, l)
			}
		case record.Close:
			if l.Stream == stream {
				closed = l
			}
		}
	}
	return messages, closed
}

func requestLine(messages []record.Message) record.Message {
	return messages[slices.IndexFunc(messages, func(m record.Message) bool { return m.Dir == record.DirRequest })]
}

func answerLine(messages []record.Message) record.Message {
	return messages[slices.IndexFunc(messages, func(m record.Message) bool { return m.Dir == record.DirResponse })]
}

const hold = 100 * time.Millisecond

func TestHoldsARequestAndSendsOtherBytes(t *testing.T) {
	for name, altered := range map[string]bool{"held only, as a twin": false, "held and altered": true} {
		t.Run(name, func(t *testing.T) {
			asIs, other := update(t, true), update(t, false)
			etcd := &script{replies: map[string]func([]byte) ([][]byte, error){txnMethod: always(nil, accepted(t))}}
			p, requestLog := start2(t, etcd.start(t), onRequest(func(now time.Time, got []byte) (breaks.Verdict, error) {
				v := breaks.Verdict{Until: now.Add(hold)}
				if altered {
					v.Bytes = other
				}
				return v, nil
			}))
			got, end := receive(call(context.Background(), t, p.addr, txnMethod, asIs))
			if end != io.EOF || len(got) != 1 {
				t.Fatalf("got %d answers and %v", len(got), end)
			}
			want, did, condition := asIs, record.DidHeld, int64(3)
			if altered {
				want, did, condition = other, record.DidAltered, -1
			}
			if sent := etcd.requests()[0].bytes; !slices.Equal(sent, want) {
				t.Errorf("etcd got %x, want %x", sent, want)
			}
			messages, _ := lines(p.finished(t), 1)
			m := requestLine(messages)
			if m.Did != did || m.HashIn != sum(asIs) || m.HashOut != sum(want) {
				t.Errorf("the line says %+v, want did %q", m, did)
			}
			if m.TOut-m.TIn < hold.Microseconds() {
				t.Errorf("held for %d us, want %v", m.TOut-m.TIn, hold)
			}
			if m.CallIn.Condition.N != 3 || m.CallOut.Condition.N != condition || m.CallIn.Key != ghost {
				t.Errorf("call_in %+v, call_out %+v", m.CallIn.CallRequest, m.CallOut.CallRequest)
			}
			// The request log lists what the client asked, whatever etcd got.
			if requestLog.String() != "KV/Txn if[mod equal set] then[put] else[]\n" {
				t.Errorf("request log: %q", requestLog.String())
			}
		})
	}
}

func TestHoldsAnAnswer(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){txnMethod: always(nil, accepted(t))}}
	p, _ := start2(t, etcd.start(t), onAnswer(func(now time.Time, _ []byte, _ error) (breaks.Verdict, error) {
		return breaks.Verdict{Until: now.Add(hold)}, nil
	}))
	got, end := receive(call(context.Background(), t, p.addr, txnMethod, update(t, true)))
	if end != io.EOF || len(got) != 1 || !slices.Equal(got[0], accepted(t)) {
		t.Fatalf("got %x and %v", got, end)
	}
	messages, closed := lines(p.finished(t), 1)
	m := answerLine(messages)
	if m.Did != record.DidHeld || m.TOut-m.TIn < hold.Microseconds() || m.HashIn != m.HashOut || !m.CallOut.Accepted {
		t.Errorf("the line of the held answer: %+v", m)
	}
	if closed.Status != "OK" || closed.Ending.StatusIn != "OK" || closed.Ending.Did != "" {
		t.Errorf("close: %+v %+v", closed, closed.Ending)
	}
}

func TestHoldsARefusal(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: always(rpctypes.ErrGRPCCompacted)}}
	p, _ := start2(t, etcd.start(t), onAnswer(func(now time.Time, answer []byte, refused error) (breaks.Verdict, error) {
		if answer != nil || !breaks.Compacted(refused) {
			t.Errorf("the flag was told %x %v", answer, refused)
		}
		return breaks.Verdict{Until: now.Add(hold)}, nil
	}))
	_, end := receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
	if status.Code(end) != codes.OutOfRange {
		t.Fatalf("got %v", end)
	}
	_, closed := lines(p.finished(t), 1)
	e := closed.Ending
	if e.Did != record.DidHeld || closed.T-e.TIn < hold.Microseconds() || closed.Status != "OutOfRange" ||
		e.StatusIn != "OutOfRange" || !e.Compacted {
		t.Errorf("close: %+v %+v", closed, e)
	}
}

// The held message never left: the log must say so, and etcd must not get it.
func TestAClientThatLeavesWhileItsCallIsHeld(t *testing.T) {
	for name, c := range map[string]struct {
		side func(chan<- struct{}) *breaks.Break
		end  error
		asks int
	}{
		"a request": {func(decided chan<- struct{}) *breaks.Break {
			return onRequest(func(now time.Time, _ []byte) (breaks.Verdict, error) {
				close(decided)
				return breaks.Verdict{Until: now.Add(time.Hour)}, nil
			})
		}, nil, 0},
		"an altered request": {func(decided chan<- struct{}) *breaks.Break {
			return onRequest(func(now time.Time, _ []byte) (breaks.Verdict, error) {
				close(decided)
				return breaks.Verdict{Bytes: []byte("other"), Until: now.Add(time.Hour)}, nil
			})
		}, nil, 0},
		"a refusal": {func(decided chan<- struct{}) *breaks.Break {
			return onAnswer(func(now time.Time, _ []byte, _ error) (breaks.Verdict, error) {
				close(decided)
				return breaks.Verdict{Until: now.Add(time.Hour)}, nil
			})
		}, rpctypes.ErrGRPCCompacted, 1},
	} {
		t.Run(name, func(t *testing.T) {
			etcd := &script{replies: map[string]func([]byte) ([][]byte, error){rangeMethod: always(c.end)}}
			decided := make(chan struct{})
			p, _ := startWith(t, Options{Etcd: etcd.start(t), Break: c.side(decided), limit: roomy})
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			call(ctx, t, p.addr, rangeMethod, rangeRequest(t))
			await(t, decided)
			leave()
			p.awaitClose(t)
			messages, closed := lines(p.finished(t), 1)
			if len(etcd.requests()) != c.asks || closed.Status != "Canceled" {
				t.Errorf("etcd got %d requests, close %+v", len(etcd.requests()), closed)
			}
			if m := requestLine(messages); c.asks == 0 && (m.TOut != 0 || m.Did != record.DidHeld || m.CallOut != nil) {
				t.Errorf("the line of a request that never left: %+v", m)
			}
		})
	}
}
