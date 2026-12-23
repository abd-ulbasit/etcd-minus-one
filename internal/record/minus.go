package record

import (
	"encoding/json"
	"fmt"

	"google.golang.org/grpc/codes"
)

// The values of the fields of minus.jsonl.
const (
	DirRequest  = "request"
	DirResponse = "response"

	DidNothing = ""
	DidHid     = "hid"
	DidHeld    = "held"

	EventPut    = "PUT"
	EventDelete = "DELETE"
)

// Log is minus.jsonl.
type Log struct {
	Run   Run
	Lines []LogLine // in the order of the file
}

// LogLine is an Open, a Message or a Close.
type LogLine interface {
	Line
	inLog()
}

// Messages returns the message lines in the order of the file.
func (l Log) Messages() []Message {
	var messages []Message
	for _, line := range l.Lines {
		if m, ok := line.(Message); ok {
			messages = append(messages, m)
		}
	}
	return messages
}

// Open says that a stream began.
type Open struct {
	Stream int    `json:"stream"`
	Method string `json:"method"`
	T      int64  `json:"t"`
}

// Message is one message as minus got it and as it sent it on.
type Message struct {
	Stream  int    `json:"stream"`
	Dir     string `json:"dir"`
	Pos     int    `json:"pos"` // 1, 2, 3 per stream and direction
	TIn     int64  `json:"t_in"`
	TOut    int64  `json:"t_out"` // 0 when the message was not sent on
	HashIn  string `json:"hash_in"`
	HashOut string `json:"hash_out"` // "" when the message was not sent on
	Did     string `json:"did"`
	// WatchResponse is nil for every other message, so check it before reading its fields.
	*WatchResponse
}

// WatchResponse is what minus reads inside a response of a watch.
type WatchResponse struct {
	Watch     int64  `json:"watch"`    // the watch ID, which may be 0 or -1
	Revision  int64  `json:"revision"` // from the header
	EventsIn  Events `json:"events_in"`
	EventsOut Events `json:"events_out"`
}

// Event is one change in a watch response, without its value.
type Event struct {
	Type     string `json:"type"`
	Key      string `json:"key"`
	Revision int64  `json:"revision"`
}

// Events is written as [] when there are none: null would read as "not recorded".
type Events []Event

func (e Events) MarshalJSON() ([]byte, error) {
	if e == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Event(e))
}

// Close says how a stream ended.
type Close struct {
	Stream int    `json:"stream"`
	Status string `json:"status"` // the name of a gRPC code, such as "OK"
	T      int64  `json:"t"`
}

func (Open) kind() string    { return "open" }
func (Message) kind() string { return "message" }
func (Close) kind() string   { return "close" }

func (Open) inLog()    {}
func (Message) inLog() {}
func (Close) inLog()   {}

func (o *Open) UnmarshalJSON(data []byte) error {
	type plain Open
	_, err := strict(data, (*plain)(o), []string{"stream", "method", "t"})
	return err
}

func (m *Message) UnmarshalJSON(data []byte) error {
	type plain Message
	watch := []string{"watch", "revision", "events_in", "events_out"}
	required := []string{"stream", "dir", "pos", "t_in", "t_out", "hash_in", "hash_out", "did"}
	found, err := strict(data, (*plain)(m), required, watch...)
	if err != nil {
		return err
	}
	return allOrNone(found, watch, "a watch response needs watch, revision, events_in and events_out")
}

func (e *Event) UnmarshalJSON(data []byte) error {
	type plain Event
	_, err := strict(data, (*plain)(e), []string{"type", "key", "revision"})
	return err
}

func (c *Close) UnmarshalJSON(data []byte) error {
	type plain Close
	_, err := strict(data, (*plain)(c), []string{"stream", "status", "t"})
	return err
}

func (o Open) check() error {
	return first(atLeast1("stream", int64(o.Stream)), notEmpty("method", o.Method), timeSet("t", o.T))
}

func (m Message) check() error {
	if (m.TOut == 0) != (m.HashOut == "") || m.TOut < 0 {
		return fmt.Errorf("t_out %d and hash_out %q: a message has both, or was not sent and has neither", m.TOut, m.HashOut)
	}
	if m.WatchResponse != nil {
		if m.Dir != DirResponse {
			return fmt.Errorf("only a response has watch fields: dir %q", m.Dir)
		}
		if err := m.WatchResponse.check(); err != nil {
			return err
		}
	}
	return first(
		atLeast1("stream", int64(m.Stream)),
		oneOf("dir", m.Dir, DirRequest, DirResponse),
		atLeast1("pos", int64(m.Pos)),
		timeSet("t_in", m.TIn),
		notEmpty("hash_in", m.HashIn),
		utf8Text("hash_out", m.HashOut),
		oneOf("did", m.Did, DidNothing, DidHid, DidHeld))
}

// A header revision of 0 is real: etcd 3.7.5 sends it when it cancels a watch from a compacted revision.
func (w WatchResponse) check() error {
	if w.Revision < 0 {
		return fmt.Errorf("revision %d is below 0", w.Revision)
	}
	for _, events := range []Events{w.EventsIn, w.EventsOut} {
		for _, e := range events {
			if err := first(oneOf("event type", e.Type, EventPut, EventDelete),
				notEmpty("key", e.Key), atLeast1("event revision", e.Revision)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c Close) check() error {
	return first(atLeast1("stream", int64(c.Stream)), grpcCode(c.Status), timeSet("t", c.T))
}

func grpcCode(name string) error {
	for code := codes.OK; code <= codes.Unauthenticated; code++ {
		if code.String() == name {
			return nil
		}
	}
	return fmt.Errorf("status %q is not the name of a gRPC code", name)
}
