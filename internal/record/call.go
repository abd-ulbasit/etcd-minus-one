package record

import "fmt"

// The values of CallRequest.Op: what the call does with its key. A Txn does what its success part does,
// and is a range when that part writes nothing.
const (
	CallRange   = "range"
	CallPut     = "put"
	CallDelete  = "delete"
	CallCompact = "compact"
)

// Call is call_in or call_out of a message: what minus reads inside a request or an answer of a call
// of the KV service, without values. Exactly one of the two parts is set, by the direction.
type Call struct {
	*CallRequest
	*CallAnswer
}

// CallRequest is the call of a request.
type CallRequest struct {
	Op        string `json:"op"`
	Key       string `json:"key"`
	End       string `json:"end"`
	Asked     int64  `json:"asked"`     // the revision asked for, 0 for the newest
	Condition Number `json:"condition"` // the revision in a Txn's condition, -1 without one
	Limit     int64  `json:"limit"`     // 0 without one
}

// CallAnswer is the call of a response.
type CallAnswer struct {
	Revision int64 `json:"revision"` // from the header
	Count    int64 `json:"count"`
	Newest   int64 `json:"newest"` // the highest change revision among the returned keys
	Accepted bool  `json:"accepted"`
}

func (c *Call) UnmarshalJSON(data []byte) error {
	type plain Call
	request := []string{"op", "key", "end", "asked", "condition", "limit"}
	answer := []string{"revision", "count", "newest", "accepted"}
	found, err := strict(data, (*plain)(c), nil, append(append([]string{}, request...), answer...)...)
	if err != nil {
		return fmt.Errorf("in a call: %w", err)
	}
	if len(found) == 0 {
		return fmt.Errorf("a call with no fields")
	}
	if err := allOrNone(found, request, "the call of a request needs op, key, end, asked, condition and limit"); err != nil {
		return err
	}
	return allOrNone(found, answer, "the call of an answer needs revision, count, newest and accepted")
}

// check wants the part that fits the direction of the message, and only that one.
func (c *Call) check(dir, method string) error {
	if dir == DirRequest {
		if c.CallRequest == nil || c.CallAnswer != nil {
			return fmt.Errorf("the call of a request has op, key, end, asked, condition and limit, and no other field")
		}
		return c.CallRequest.check(method)
	}
	if c.CallAnswer == nil || c.CallRequest != nil {
		return fmt.Errorf("the call of an answer has revision, count, newest and accepted, and no other field")
	}
	return c.CallAnswer.check(method)
}

// check also wants what the method can do. A forgotten condition would read as 0, which says
// "the key must not exist", so it has to be set.
func (r CallRequest) check(method string) error {
	// A compaction names a revision and no key. Every other call names a key.
	keys := notEmpty("key", r.Key)
	if r.Op == CallCompact && (r.Key != "" || r.End != "") {
		keys = fmt.Errorf("a compaction has no key: key %q, end %q", r.Key, r.End)
	} else if r.Op == CallCompact {
		keys = nil
	}
	switch {
	case !r.Condition.Set:
		return fmt.Errorf("the call of a request needs a condition, -1 without one")
	case method != methodTxn && r.Condition.N != -1:
		return fmt.Errorf("condition %d: only a Txn has one, %s says -1", r.Condition.N, method)
	}
	return first(
		keys, oneOf("op", r.Op, ops[method]...), utf8Text("end", r.End),
		atLeast("asked", r.Asked, 0), atLeast("condition", r.Condition.N, -1), atLeast("limit", r.Limit, 0))
}

// etcd fills the revision of every answer but those of a RangeStream before its last one, which have
// no header. So 0 from another method means that it was not read.
func (a CallAnswer) check(method string) error {
	low := int64(1)
	if method == methodRangeStream {
		low = 0
	}
	return first(atLeast("revision", a.Revision, low), atLeast("count", a.Count, 0), atLeast("newest", a.Newest, 0))
}

const (
	methodRangeStream = "/etcdserverpb.KV/RangeStream"
	methodTxn         = "/etcdserverpb.KV/Txn"
)

// ops are the methods whose messages carry call_in and call_out, each with what it can do.
var ops = map[string][]string{
	"/etcdserverpb.KV/Range": {CallRange}, methodRangeStream: {CallRange},
	"/etcdserverpb.KV/Put": {CallPut}, "/etcdserverpb.KV/DeleteRange": {CallDelete},
	"/etcdserverpb.KV/Compact": {CallCompact}, methodTxn: {CallRange, CallPut, CallDelete},
}

// checkCalls is what format 2 wants of a message on a stream of this method. A call has call_in,
// and call_out if it was sent on. Other methods have neither.
func (m Message) checkCalls(method string) error {
	sent := m.TOut != 0
	switch {
	case ops[method] == nil && (m.CallIn != nil || m.CallOut != nil):
		return fmt.Errorf("%s is not a call that has call_in and call_out", method)
	case ops[method] == nil:
		return nil
	case m.CallIn == nil:
		return fmt.Errorf("format 2 needs call_in on a message of %s", method)
	case sent != (m.CallOut != nil):
		return fmt.Errorf("a message of %s has call_out if it was sent, and only then: t_out %d", method, m.TOut)
	}
	if err := m.CallIn.check(m.Dir, method); err != nil {
		return fmt.Errorf("call_in: %w", err)
	}
	if sent {
		if err := m.CallOut.check(m.Dir, method); err != nil {
			return fmt.Errorf("call_out: %w", err)
		}
	}
	return nil
}
