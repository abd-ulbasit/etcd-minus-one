package minus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const rawWatch = "/etcdserverpb.Watch/Watch"

// change is one event of a watch response.
func change(typ mvccpb.Event_EventType, key string, revision int64) *mvccpb.Event {
	event := &mvccpb.Event{Type: typ, Kv: &mvccpb.KeyValue{Key: []byte(key), ModRevision: revision}}
	if typ == mvccpb.Event_PUT {
		event.Kv.CreateRevision = revision // etcd gives every put one, and the log refuses one without
	}
	return event
}

// response is a watch response as bytes. Field 1000 is unknown to it: re-encoding could move or lose it.
func response(t *testing.T, events ...*mvccpb.Event) []byte {
	t.Helper()
	b, err := proto.Marshal(&pb.WatchResponse{Header: &pb.ResponseHeader{Revision: 9}, WatchId: 4, Events: events})
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte{0xc0, 0x3e, 0x01}, b...)
}

var (
	gone  = change(mvccpb.Event_DELETE, ghost, 3)
	later = change(mvccpb.Event_PUT, keep, 4)
)

// answers is an etcd that answers the first request with these messages and then ends with end.
func answers(t *testing.T, end error, messages ...[]byte) string {
	t.Helper()
	return serve(t, standIn(func(_ any, s grpc.ServerStream) error {
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			return err
		}
		for _, message := range messages {
			if err := s.SendMsg(&message); err != nil {
				return err
			}
		}
		return end
	}))
}

// call opens a stream of method on the proxy and sends one request on it.
func call(ctx context.Context, t *testing.T, addr, method string, request []byte) grpc.ClientStream {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	t.Cleanup(cancel)
	s, err := conn.NewStream(ctx, bothWays, method)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendMsg(&request); err != nil {
		t.Fatal(err)
	}
	return s
}

// receive reads until the stream ends.
func receive(s grpc.ClientStream) (got [][]byte, end error) {
	for {
		var m []byte
		if err := s.RecvMsg(&m); err != nil {
			return got, err
		}
		got = append(got, m)
	}
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func TestWithoutAFlagEveryByteIsPassedOnAndHashed(t *testing.T) {
	sent := [][]byte{response(t, gone), response(t), response(t, later, gone)}
	p := start(t, answers(t, nil, sent...), -1)
	request := []byte{0xc0, 0x3e, 0x01}
	s := call(context.Background(), t, p.addr, rawWatch, request)
	got, end := receive(s)
	if end != io.EOF || !slices.EqualFunc(got, sent, bytes.Equal) {
		t.Fatalf("got %x and %v, want %x and a clean end", got, end, sent)
	}
	log := p.finished(t)
	messages := log.Messages()
	if len(messages) != 4 || len(log.Lines) != 6 {
		t.Fatalf("want open, 4 messages and close, got %+v", log.Lines)
	}
	if open := log.Lines[0].(record.Open); open.Method != rawWatch || open.Stream != 1 {
		t.Errorf("open line: %+v", open)
	}
	if closed := log.Lines[5].(record.Close); closed.Status != "OK" || closed.Stream != 1 {
		t.Errorf("close line: %+v", closed)
	}
	// The request line may be written after the answers, so it is found by its direction.
	want := map[string][][]byte{record.DirRequest: {request}, record.DirResponse: sent}
	pos := map[string]int{}
	for _, m := range messages {
		i := pos[m.Dir]
		pos[m.Dir]++
		if m.Pos != i+1 || m.HashIn != sum(want[m.Dir][i]) || m.HashOut != m.HashIn || m.Did != "" || m.TOut < m.TIn {
			t.Errorf("%s %d: %+v", m.Dir, i+1, m)
		}
		if (m.WatchResponse != nil) != (m.Dir == record.DirResponse) {
			t.Errorf("%s %d has watch fields %+v", m.Dir, i+1, m.WatchResponse)
		}
	}
	last := messages[len(messages)-1]
	if last.Dir == record.DirResponse && (last.Watch != 4 || last.Revision != 9 || len(last.EventsIn) != 2) {
		t.Errorf("watch fields: %+v", last.WatchResponse)
	}
}

// A response with other events keeps them. Other methods never go through the flag.
func TestCutsOnlyTheChangeAndOnlyOnAWatch(t *testing.T) {
	both := response(t, gone, later)
	for method, want := range map[string][]byte{rawWatch: response(t, later), method: both} {
		p := start(t, answers(t, nil, both), 0)
		// Of a call of KV the log also keeps the call, so that one has to be a request with a key.
		var request []byte
		if method != rawWatch {
			request = marshal(t, &pb.RangeRequest{Key: []byte(keep)})
		}
		got, _ := receive(call(context.Background(), t, p.addr, method, request))
		if len(got) != 1 || !bytes.Equal(got[0], want) {
			t.Fatalf("%s: got %x, want %x", method, got, want)
		}
		for _, m := range p.finished(t).Messages() {
			if m.Dir != record.DirResponse {
				continue
			}
			did := map[bool]string{true: record.DidHid, false: record.DidNothing}[method == rawWatch]
			if m.Did != did || m.HashIn != sum(both) || m.HashOut != sum(want) {
				t.Errorf("%s: %+v", method, m)
			}
			if method == rawWatch && (len(m.EventsIn) != 2 || len(m.EventsOut) != 1 || m.EventsOut[0].Key != keep) {
				t.Errorf("events: %+v", m.WatchResponse)
			}
		}
	}
}

// The flag looks at every answer of a watch, however many came before.
func TestHidesAChangeAfterManyAnswers(t *testing.T) {
	var sent [][]byte
	for range 2 * queued {
		sent = append(sent, response(t, later))
	}
	p := start(t, answers(t, nil, append(sent, response(t, gone))...), 0)
	got, end := receive(call(context.Background(), t, p.addr, rawWatch, nil))
	if end != io.EOF || len(got) != len(sent) {
		t.Errorf("got %d answers and %v, want %d and a clean end", len(got), end, len(sent))
	}
}

// The end of a stream is behind the held message too: the change is late, not lost.
func TestAHeldChangeStillArrivesWhenEtcdEndsTheStream(t *testing.T) {
	sent := [][]byte{response(t, gone), response(t, later)}
	p := start(t, answers(t, status.Error(codes.OutOfRange, "from etcd"), sent...), 300*time.Millisecond)
	got, end := receive(call(context.Background(), t, p.addr, rawWatch, nil))
	if !slices.EqualFunc(got, sent, bytes.Equal) || status.Code(end) != codes.OutOfRange {
		t.Fatalf("got %x and %v", got, end)
	}
	log := p.finished(t)
	if closed, ok := log.Lines[len(log.Lines)-1].(record.Close); !ok || closed.Status != "OutOfRange" {
		t.Errorf("want the close line to say OutOfRange, got %+v", log.Lines)
	}
}

func TestLogsWhatNeverLeftWhenTheStreamEndsFirst(t *testing.T) {
	for name, stop := range map[string]func(*logged, context.CancelFunc){
		// The close line is waited for: stopping minus must not be what ends the stream.
		"the client leaves": func(p *logged, leave context.CancelFunc) {
			leave()
			p.awaitClose(t)
		},
		"minus is stopped": func(p *logged, _ context.CancelFunc) { p.server.Stop() },
	} {
		t.Run(name, func(t *testing.T) {
			before := response(t)
			tap, queued := asked(4) // all three answers are decided about
			p := start(t, answers(t, nil, before, response(t, gone), response(t, later)), time.Hour, tap)
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			s := call(ctx, t, p.addr, rawWatch, nil)
			var got []byte
			if err := s.RecvMsg(&got); err != nil {
				t.Fatal(err)
			}
			await(t, queued)
			stop(p, leave)
			checkHeldNeverLeft(t, p.finished(t))
		})
	}
}

func checkHeldNeverLeft(t *testing.T, log record.Log) {
	t.Helper()
	var lines []string
	for _, line := range log.Lines {
		switch l := line.(type) {
		case record.Message:
			if l.Dir == record.DirResponse {
				lines = append(lines, fmt.Sprintf("%d %q sent=%v out=%d", l.Pos, l.Did, l.TOut != 0, len(l.EventsOut)))
			}
		case record.Close:
			lines = append(lines, "close "+l.Status)
		}
	}
	want := []string{`1 "" sent=true out=0`, `2 "held" sent=false out=0`, `3 "" sent=false out=0`, "close Canceled"}
	if !slices.Equal(lines, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// Each of these ends the program, so each runs in a program of its own.
func TestStopsRatherThanLeaveAHole(t *testing.T) {
	fragment, err := proto.Marshal(&pb.WatchResponse{Fragment: true})
	if err != nil {
		t.Fatal(err)
	}
	// One held change, and one answer more than may wait behind it.
	crowd := [][]byte{response(t, gone)}
	for range queued + 1 {
		crowd = append(crowd, response(t, later))
	}
	cases := map[string]struct {
		late    time.Duration
		answers [][]byte
		says    string
	}{
		"a response the flag cannot judge": {0, [][]byte{fragment}, "it is a fragment"},
		"a response the log cannot read":   {-1, [][]byte{{0xff}}, "reading a watch response for the message log"},
		// A key that is not UTF-8 would be changed by JSON, so the writer refuses the line.
		"a line that cannot be written": {-1,
			[][]byte{response(t, change(mvccpb.Event_PUT, "\xff", 1))}, "writing the message log"},
		"a put that names no create": {-1, [][]byte{response(t, &mvccpb.Event{Type: mvccpb.Event_PUT,
			Kv: &mvccpb.KeyValue{Key: []byte(keep), ModRevision: 8}})}, "created 0 on a put at revision 8"},
		"a put created after its own revision": {-1, [][]byte{response(t, &mvccpb.Event{Type: mvccpb.Event_PUT,
			Kv: &mvccpb.KeyValue{Key: []byte(keep), CreateRevision: 99, ModRevision: 8}})}, "created 99 on a put at revision 8"},
		// Reading would stop, and later answers would get a t_in from after the release.
		"more waiting behind a held change than fit": {time.Hour, crowd, "no room"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if os.Getenv("MINUS_HOLE") != "" {
				p := start(t, answers(t, nil, c.answers...), c.late)
				receive(call(context.Background(), t, p.addr, rawWatch, nil))
				return
			}
			child := exec.Command(os.Args[0], "-test.run=^TestStopsRatherThanLeaveAHole$/^"+strings.ReplaceAll(name, " ", "_")+"$")
			child.Env = append(os.Environ(), "MINUS_HOLE=1")
			out, err := child.CombinedOutput()
			if err == nil || !strings.Contains(string(out), c.says) {
				t.Errorf("want the program to stop and say %q, got %v:\n%s", c.says, err, out)
			}
		})
	}
}
