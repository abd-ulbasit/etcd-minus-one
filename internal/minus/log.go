package minus

import (
	"crypto/sha256"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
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
	line   record.Message // what is known when it comes in
	watch  bool           // a watch response
	in     []byte
	out    []byte
	at     time.Time // not before this
	hidden bool      // nothing is to leave
	did    string    // what the flag did to it
}

// decided applies what package breaks said. No message back means that all of it was hidden.
func (m message) decided(outs []breaks.Out) message {
	if len(outs) == 0 {
		m.hidden, m.did = true, record.DidHid
		return m
	}
	m.out, m.at, m.did = outs[0].Bytes, outs[0].At, outs[0].Did
	return m
}

// messageLog writes minus.jsonl. Without a writer it does nothing and decodes nothing.
type messageLog struct {
	out     *record.Writer
	clock   record.Clock
	streams atomic.Int64
}

func (l *messageLog) add(line record.Line) {
	if l.out == nil {
		return
	}
	if err := l.out.Add(line); err != nil {
		log.Fatalf("writing the message log: %v", err) // a log with holes is worse than none
	}
}

// open writes the open line of a new stream and returns its number.
func (l *messageLog) open(method string) int {
	id := int(l.streams.Add(1))
	l.add(record.Open{Stream: id, Method: method, T: l.clock.Now()})
	return id
}

func (l *messageLog) close(id int, ended error) {
	l.add(record.Close{Stream: id, Status: status.Code(ended).String(), T: l.clock.Now()})
}

// received notes a message as it came in, to pass on as it is unless the flag decides otherwise.
func (l *messageLog) received(id int, s side, pos int, now time.Time, data []byte) message {
	dir := record.DirResponse
	if s == requestSide {
		dir = record.DirRequest
	}
	return message{
		line:  record.Message{Stream: id, Dir: dir, Pos: pos, TIn: l.clock.At(now)},
		watch: s == watchSide, in: data, out: data, at: now,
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
		line.WatchResponse = mustWatchFields(m.in)
		line.EventsOut = nil
		if left {
			line.EventsOut = mustWatchFields(m.out).EventsIn
		}
	}
	l.add(line)
}

func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// mustWatchFields ends the program on a response it cannot read: its line would be a hole.
func mustWatchFields(data []byte) *record.WatchResponse {
	fields, err := watchFields(data)
	if err != nil {
		log.Fatalf("reading a watch response for the message log, %d bytes: %v", len(data), err)
	}
	return fields
}

// watchFields reads what the log keeps of a watch response: everything but the values.
func watchFields(data []byte) (*record.WatchResponse, error) {
	var decoded pb.WatchResponse
	if err := proto.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	fields := &record.WatchResponse{Watch: decoded.WatchId, Revision: decoded.GetHeader().GetRevision()}
	for _, e := range decoded.Events {
		fields.EventsIn = append(fields.EventsIn, record.Event{
			Type: e.GetType().String(), Key: string(e.GetKv().GetKey()), Revision: e.GetKv().GetModRevision(),
		})
	}
	return fields, nil
}
