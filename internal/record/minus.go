package record

import (
	"encoding/json"
	"fmt"
)

// The values of the fields of minus.jsonl.
const (
	DirRequest  = "request"
	DirResponse = "response"

	DidNothing = ""
	DidHid     = "hid"
	DidHeld    = "held"
	// The four below are in format 2 only.
	DidSwapped  = "swapped"
	DidDoubled  = "doubled"
	DidOvertook = "overtook"
	DidAltered  = "altered"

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
	// For is the stream this call of minus's own belongs to, 0 for a call of the client. Format 2 only.
	For int `json:"for,omitempty"`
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
	// CallIn and CallOut are the call as it came in and as it was sent on. Format 2 only, see checkCalls.
	CallIn  *Call `json:"call_in,omitempty"`
	CallOut *Call `json:"call_out,omitempty"`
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
	// Created is the revision at which the key was created, 0 for a delete. It is a create when
	// Created equals Revision. Format 2 only.
	Created Number `json:"created,omitzero"`
}

// Events is written as [] when there are none: null would read as "not recorded".
type Events []Event

func (e Events) MarshalJSON() ([]byte, error) {
	if e == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Event(e))
}

func (Open) kind() string    { return "open" }
func (Message) kind() string { return "message" }

func (Open) inLog()    {}
func (Message) inLog() {}

func (o *Open) UnmarshalJSON(data []byte) error {
	type plain Open
	found, err := strict(data, (*plain)(o), []string{"stream", "method", "t"}, "for")
	if err != nil {
		return err
	}
	return refuseEmpty(found, "for")
}

func (m *Message) UnmarshalJSON(data []byte) error {
	type plain Message
	watch := []string{"watch", "revision", "events_in", "events_out"}
	required := []string{"stream", "dir", "pos", "t_in", "t_out", "hash_in", "hash_out", "did"}
	found, err := strict(data, (*plain)(m), required, append([]string{"call_in", "call_out"}, watch...)...)
	if err != nil {
		return err
	}
	return allOrNone(found, watch, "a watch response needs watch, revision, events_in and events_out")
}

func (e *Event) UnmarshalJSON(data []byte) error {
	type plain Event
	_, err := strict(data, (*plain)(e), []string{"type", "key", "revision"}, "created")
	return err
}

func (o Open) check(v2 bool) error {
	if o.For != 0 {
		if err := first(inFormat2(v2, "for", true), atLeast1("for", int64(o.For))); err != nil {
			return err
		}
	}
	return first(atLeast1("stream", int64(o.Stream)), notEmpty("method", o.Method), timeSet("t", o.T))
}

func (m Message) check(v2 bool) error {
	if (m.TOut == 0) != (m.HashOut == "") || m.TOut < 0 {
		return fmt.Errorf("t_out %d and hash_out %q: a message has both, or was not sent and has neither", m.TOut, m.HashOut)
	}
	if m.WatchResponse != nil {
		if m.Dir != DirResponse {
			return fmt.Errorf("only a response has watch fields: dir %q", m.Dir)
		}
		if err := m.WatchResponse.check(v2); err != nil {
			return err
		}
	}
	if !v2 && (m.CallIn != nil || m.CallOut != nil) {
		return inFormat2(v2, "call_in and call_out", true)
	}
	return first(
		atLeast1("stream", int64(m.Stream)),
		oneOf("dir", m.Dir, DirRequest, DirResponse),
		atLeast1("pos", int64(m.Pos)),
		timeSet("t_in", m.TIn),
		notEmpty("hash_in", m.HashIn),
		utf8Text("hash_out", m.HashOut),
		oneOfIn(v2, "did", m.Did, []string{DidNothing, DidHid, DidHeld},
			DidSwapped, DidDoubled, DidOvertook, DidAltered))
}

// A header revision of 0 is real: etcd 3.7.5 sends it when it cancels a watch from a compacted revision.
func (w WatchResponse) check(v2 bool) error {
	if w.Revision < 0 {
		return fmt.Errorf("revision %d is below 0", w.Revision)
	}
	for _, events := range []Events{w.EventsIn, w.EventsOut} {
		for _, e := range events {
			if err := e.check(v2); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e Event) check(v2 bool) error {
	if err := first(oneOf("event type", e.Type, EventPut, EventDelete), notEmpty("key", e.Key),
		atLeast1("event revision", e.Revision), inFormat2(v2, "created", e.Created.Set)); err != nil {
		return err
	}
	switch created := e.Created.N; {
	case !v2:
		return nil
	case e.Type == EventDelete && created != 0:
		return fmt.Errorf("created %d on a delete: it must be 0", created)
	case e.Type == EventPut && (created < 1 || created > e.Revision):
		return fmt.Errorf("created %d on a put at revision %d", created, e.Revision)
	}
	return nil
}
