package minus

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Row 6 in small: what is asked first reaches etcd before the client hears of the answer.
func TestAsksFirstOnAStreamOfItsOwn(t *testing.T) {
	own := marshal(t, &pb.DeleteRangeRequest{Key: []byte(ghost)})
	deleted := marshal(t, &pb.DeleteRangeResponse{Header: &pb.ResponseHeader{Revision: 5}, Deleted: 1,
		PrevKvs: []*mvccpb.KeyValue{{Key: []byte(ghost), ModRevision: 4, Value: []byte("secret")}}})
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		txnMethod: always(nil, accepted(t)), deleteMethod: always(nil, deleted)}}
	var checked [][]byte
	p, requestLog := startWith(t, Options{Etcd: etcd.start(t), limit: roomy,
		Break: onAnswer(func(time.Time, []byte, error) (breaks.Verdict, error) {
			return breaks.Verdict{First: []breaks.Ask{{Method: deleteMethod, Request: own,
				Check: func(answers [][]byte, refused error) error { checked = answers; return refused }}}}, nil
		})})
	got, end := receive(call(context.Background(), t, p.addr, txnMethod, update(t, true)))
	if end != io.EOF || len(got) != 1 {
		t.Fatalf("got %x and %v", got, end)
	}
	if asked := etcd.requests(); len(asked) != 2 || asked[1].method != deleteMethod || !slices.Equal(asked[1].bytes, own) {
		t.Fatalf("etcd got %+v", asked)
	}
	if len(checked) != 1 || !slices.Equal(checked[0], deleted) {
		t.Errorf("the check saw %x", checked)
	}
	log := p.finished(t)
	checkOwnStream(t, log, deleteMethod, own, deleted)
	confirmed, _ := lines(log, 1)
	asked, _ := lines(log, 2)
	if answerLine(confirmed).TOut < answerLine(asked).TIn {
		t.Error("the client was told before etcd had answered what was asked first")
	}
	if c := answerLine(asked).CallIn; c.Count != 1 || c.Newest != 4 || c.Revision != 5 {
		t.Errorf("fields of the own answer: %+v", c.CallAnswer)
	}
	if requestLog.String() != "KV/Txn if[mod equal set] then[put] else[]\n" {
		t.Errorf("the request log lists more than the client asked: %q", requestLog.String())
	}
}

// checkOwnStream wants stream 2 to be minus's own call for stream 1, with both its messages.
func checkOwnStream(t *testing.T, log record.Log, method string, sent []byte, answers ...[]byte) {
	t.Helper()
	i := slices.IndexFunc(log.Lines, func(l record.LogLine) bool {
		o, ok := l.(record.Open)
		return ok && o.Stream == 2
	})
	if i < 0 {
		t.Fatal("no own stream in the log")
	}
	if o := log.Lines[i].(record.Open); o.For != 1 || o.Method != method {
		t.Errorf("open line of the own call: %+v", o)
	}
	messages, closed := lines(log, 2)
	if len(messages) != 1+len(answers) || requestLine(messages).HashOut != sum(sent) || closed.Ending == nil {
		t.Fatalf("own stream: %+v %+v", messages, closed)
	}
	for i, a := range answers {
		if m := lineOf(messages, i+1); m.HashIn != sum(a) || m.HashOut != sum(a) || m.Did != "" || m.Pos != i+1 {
			t.Errorf("own answer %d: %+v", i+1, m)
		}
	}
}

// lineOf is the line of answer pos. The request line may be written after the answers.
func lineOf(messages []record.Message, pos int) record.Message {
	i := slices.IndexFunc(messages, func(m record.Message) bool { return m.Dir == record.DirResponse && m.Pos == pos })
	if i < 0 {
		return record.Message{}
	}
	return messages[i]
}

// Row 8 in small, also with the answer of a RangeStream, which comes in parts.
func TestAsksInsteadOfARefusal(t *testing.T) {
	page := func(revision int64) []byte {
		return marshal(t, &pb.RangeResponse{Header: &pb.ResponseHeader{Revision: revision}, Count: 1})
	}
	part := marshal(t, &pb.RangeStreamResponse{RangeResponse: &pb.RangeResponse{Count: 1}})
	old := marshal(t, &pb.RangeRequest{Key: []byte("k"), Revision: 2})
	newest := marshal(t, &pb.RangeRequest{Key: []byte("k")})
	for method, answers := range map[string][][]byte{rangeMethod: {page(9)}, streamMethod: {part, part}} {
		etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
			method: func(got []byte) ([][]byte, error) {
				if slices.Equal(got, old) {
					return nil, rpctypes.ErrGRPCCompacted
				}
				return answers, nil
			}}}
		flag := onAnswer(func(now time.Time, _ []byte, refused error) (breaks.Verdict, error) {
			if refused == nil {
				t.Error("an answer that minus asked for itself is not for the flag")
			}
			v := breaks.Verdict{Instead: &breaks.Ask{Method: method, Request: newest}}
			if method == streamMethod { // held and answered: the answers wait too, and say so
				v.Until = now.Add(hold)
			}
			return v, nil
		})
		p, requestLog := startWith(t, Options{Etcd: etcd.start(t), Break: flag, limit: roomy})
		got, end := receive(call(context.Background(), t, p.addr, method, old))
		if end != io.EOF || !slices.EqualFunc(got, answers, slices.Equal) {
			t.Fatalf("%s: got %x and %v", method, got, end)
		}
		log := p.finished(t)
		checkOwnStream(t, log, method, newest, answers...)
		messages, closed := lines(log, 1)
		if len(messages) != 1+len(answers) || lineOf(messages, len(answers)).HashOut != sum(answers[len(answers)-1]) {
			t.Errorf("%s: the client's stream: %+v", method, messages)
		}
		if m := lineOf(messages, 1); method == streamMethod && (m.Did != record.DidHeld || m.TOut < closed.Ending.TIn+hold.Microseconds()) {
			t.Errorf("an answer that was held: %+v", m)
		}
		e := closed.Ending
		if closed.Status != "OK" || e.StatusIn != "OutOfRange" || e.Did != record.DidAnswered || !e.Compacted {
			t.Errorf("%s: close: %+v %+v", method, closed, e)
		}
		if requestLog.String() != method[len("/etcdserverpb."):]+" one-key revision\n" {
			t.Errorf("%s: request log: %q", method, requestLog.String())
		}
	}
}

// A refusal of what was asked instead is passed on too.
func TestPassesOnARefusalOfWhatWasAskedInstead(t *testing.T) {
	etcd := &script{replies: map[string]func([]byte) ([][]byte, error){
		rangeMethod:  always(rpctypes.ErrGRPCCompacted),
		deleteMethod: always(rpctypes.ErrGRPCEmptyKey),
	}}
	p, _ := startWith(t, Options{Etcd: etcd.start(t), limit: roomy,
		Break: onAnswer(func(time.Time, []byte, error) (breaks.Verdict, error) {
			return breaks.Verdict{Instead: &breaks.Ask{Method: deleteMethod,
				Request: marshal(t, &pb.DeleteRangeRequest{Key: []byte("k")})}}, nil
		})})
	_, end := receive(call(context.Background(), t, p.addr, rangeMethod, rangeRequest(t)))
	if status.Code(end) != codes.InvalidArgument {
		t.Fatalf("got %v", end)
	}
	_, closed := lines(p.finished(t), 1)
	if closed.Status != "InvalidArgument" || closed.Ending.Did != record.DidAnswered {
		t.Errorf("close: %+v %+v", closed, closed.Ending)
	}
}
