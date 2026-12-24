package minus

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"sync/atomic"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// side says which way a message goes, and whether it is a watch response, whose changes are logged.
type side int

const (
	requestSide side = iota
	responseSide
	watchSide
)

// message is one message on its way through: what came in, and what is to leave and when.
type message struct {
	line    record.Message // what is known when it comes in
	method  string         // of its stream, for the fields of a call
	watch   bool           // a watch response
	in      []byte
	out     []byte
	arrived time.Time
	at      time.Time // not before this
	hidden  bool      // nothing is to leave
	lost    bool      // still kept back when the stream was over
	did     string    // what the flag did to it
}

// decided applies what package breaks said. No message back means that all of it was hidden.
func (m message) decided(outs []breaks.Out) message {
	if len(outs) == 0 {
		m.hidden, m.did = true, record.DidHid
		return m
	}
	m.at, m.did = outs[0].At, outs[0].Did
	if outs[0].Bytes != nil {
		m.out = outs[0].Bytes
	}
	return m
}

// messageLog writes minus.jsonl. Without a writer it does nothing and decodes nothing.
type messageLog struct {
	out     *record.Writer
	clock   record.Clock
	streams atomic.Int64
	format2 bool // the log has the fields that format 2 added
}

func (l *messageLog) add(line record.Line) {
	if l.out == nil {
		return
	}
	if err := l.out.Add(line); err != nil {
		log.Fatalf("writing the message log: %v", err) // a log with holes is worse than none
	}
}

// open writes the open line of a new stream and returns its number. of is the client's stream
// that a call of minus's own belongs to, 0 for a call of the client.
func (l *messageLog) open(method string, of int) int {
	id := int(l.streams.Add(1))
	l.add(record.Open{Stream: id, Method: method, T: l.clock.Now(), For: of})
	return id
}

func (l *messageLog) close(id int, sent error, ending *record.Ending) {
	line := record.Close{Stream: id, Status: code(sent), T: l.clock.Now()}
	if l.format2 {
		line.Ending = ending
	}
	l.add(line)
}

// code names how a stream ended. A read of a stream that ended well says EOF.
func code(ended error) string {
	if ended == io.EOF {
		return codes.OK.String()
	}
	return status.Code(ended).String()
}

// received notes a message as it came in, to pass on as it is unless the flag decides otherwise.
func (l *messageLog) received(id int, s side, pos int, now time.Time, data []byte) message {
	dir := record.DirResponse
	if s == requestSide {
		dir = record.DirRequest
	}
	return message{
		line:  record.Message{Stream: id, Dir: dir, Pos: pos, TIn: l.clock.At(now)},
		watch: s == watchSide, in: data, out: data, arrived: now, at: now,
	}
}

// write writes the line of a message once it is known whether it left. t_out is when gRPC took the
// message, not when the client got it: if the connection closes right after, as on SIGTERM, the last
// messages before a close line may be logged as sent and never arrive. A reader of the log that needs
// a message to have arrived must not count on the last ones of a stream.
func (l *messageLog) write(m message, left bool) {
	if l.out == nil {
		return
	}
	line := m.line
	line.HashIn = hash(m.in)
	// Of a message that never left, only what the flag did on purpose, or was still doing, is kept.
	if left || m.hidden || m.did == record.DidHeld {
		line.Did = m.did
	}
	if left {
		line.TOut, line.HashOut = l.clock.Now(), hash(m.out)
	}
	if m.watch {
		line.WatchResponse = l.mustWatchFields(m.in)
		line.EventsOut = nil
		if left {
			line.EventsOut = l.mustWatchFields(m.out).EventsIn
		}
	}
	if l.format2 && isCall(m.method) {
		line.CallIn = mustCallFields(m.method, line.Dir, m.in)
		if left {
			line.CallOut = mustCallFields(m.method, line.Dir, m.out)
		}
	}
	l.add(line)
}

func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// mustWatchFields ends the program on a response it cannot read: its line would be a hole.
func (l *messageLog) mustWatchFields(data []byte) *record.WatchResponse {
	fields, err := readWatch(data, l.format2)
	if err != nil {
		log.Fatalf("reading a watch response for the message log, %d bytes: %v", len(data), err)
	}
	return fields
}

// watchFields reads what the log of format 1 keeps of a watch response: everything but the values.
func watchFields(data []byte) (*record.WatchResponse, error) { return readWatch(data, false) }

// readWatch also reads when each key was created, which only format 2 has.
func readWatch(data []byte, created bool) (*record.WatchResponse, error) {
	var decoded pb.WatchResponse
	if err := proto.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	fields := &record.WatchResponse{Watch: decoded.WatchId, Revision: decoded.GetHeader().GetRevision()}
	for _, e := range decoded.Events {
		event := record.Event{
			Type: e.GetType().String(), Key: string(e.GetKv().GetKey()), Revision: e.GetKv().GetModRevision(),
		}
		if created {
			event.Created = record.Number{Set: true, N: e.GetKv().GetCreateRevision()}
		}
		fields.EventsIn = append(fields.EventsIn, event)
	}
	return fields, nil
}
