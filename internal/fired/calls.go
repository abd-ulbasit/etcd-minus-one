package fired

import (
	"fmt"

	"google.golang.org/grpc/codes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Rows 5, 6 and 9 hold or alter one message of one call. Their runs are judged by the calls in
// the log, not by the watches: in row 5 there are two updates of the key, so no watch can say
// which of them the run is about.

const (
	methodRange = "/etcdserverpb.KV/Range"
	methodTxn   = "/etcdserverpb.KV/Txn"
)

// callMark is where one variant of a row may mark a message of a call, and with what.
type callMark struct{ dir, did string }

// unary is one call of the KV service: a stream with its request and what etcd answered. A
// RangeStream, which lists use, may answer a long list in several messages.
type unary struct {
	stream  int
	method  string
	request record.Message
	answers []record.Message // in the order of pos
	answer  record.Message   // the last of them, the zero Message if etcd gave none
	status  string           // how the call ended for the client, empty if the log does not say
}

// calls are the calls that have the fields of one, the client's and those of minus itself,
// in the order of their streams.
func (x index) calls() []unary {
	var calls []unary
	for _, f := range x.order {
		if f.dir != record.DirRequest || x.flows[f][0].CallIn == nil {
			continue
		}
		c := unary{stream: f.stream, method: x.opens[f.stream].Method, request: x.flows[f][0]}
		c.status = x.closes[f.stream].Status
		c.answers = x.flows[flow{f.stream, record.DirResponse}]
		if len(c.answers) > 0 {
			c.answer = c.answers[len(c.answers)-1]
		}
		calls = append(calls, c)
	}
	return calls
}

// clientCalls leaves out the calls that minus made.
func (x index) clientCalls() []unary {
	var calls []unary
	for _, c := range x.calls() {
		if x.opens[c.stream].For == 0 {
			calls = append(calls, c)
		}
	}
	return calls
}

func (c unary) asks() record.CallRequest { return *c.request.CallIn.CallRequest }

// told is what etcd answered, all zero if it did not. Of several messages it has the highest
// revision and newest, wherever they are said: etcd puts the revision of a list in the last one.
func (c unary) told() record.CallAnswer {
	if len(c.answers) == 0 {
		return record.CallAnswer{}
	}
	all := *c.answer.CallIn.CallAnswer
	for _, part := range c.answers {
		all.Revision = max(all.Revision, part.CallIn.CallAnswer.Revision)
		all.Newest = max(all.Newest, part.CallIn.CallAnswer.Newest)
	}
	return all
}

// answered says that the client got the answer: its last message left, and the call ended OK. A
// gRPC client of a call that ended otherwise is told the error, and a list cut behind its first
// part has a last message that left too.
func (c unary) answered() bool { return c.answer.TOut != 0 && c.status == codes.OK.String() }

// accepted is a confirmed write: etcd accepted it and the answer left.
func (c unary) accepted() bool { return c.answered() && c.told().Accepted }

// on says that the call names this one key, and no range of keys.
func (c unary) on(key string) bool { return c.asks().Key == key && c.asks().End == "" }

// writes says that the call is a Txn that puts the key, which is how Kubernetes writes.
func (c unary) writes(key string) bool {
	return c.method == methodTxn && c.asks().Op == record.CallPut && c.on(key)
}

// creates is a write on the condition that there is no key yet, updates one on a revision of it.
func (c unary) creates(key string) bool { return c.writes(key) && c.asks().Condition.N == 0 }
func (c unary) updates(key string) bool { return c.writes(key) && c.asks().Condition.N > 0 }

// gets says that the call is a read of the one key.
func (c unary) gets(key string) bool {
	return c.method == methodRange && c.asks().Op == record.CallRange && c.on(key)
}

// marked are the messages the flag says it touched.
func (x index) marked() []record.Message {
	var marked []record.Message
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.Did != record.DidNothing {
				marked = append(marked, m)
			}
		}
	}
	return marked
}

// theMarkedCall is for the rows in which the flag touches one message. With two we could not
// say which one the run is about.
func (x index) theMarkedCall() (unary, error) {
	marked := x.marked()
	if len(marked) != 1 {
		return unary{}, fmt.Errorf("rule: minus touches one message of one call: %d are marked", len(marked))
	}
	for _, c := range x.clientCalls() {
		if c.stream == marked[0].Stream && marked[0].WatchResponse == nil {
			return c, nil
		}
	}
	return unary{}, fmt.Errorf("rule: the marked message belongs to a call of the client: stream %d, pos %d",
		marked[0].Stream, marked[0].Pos)
}

func (x index) checkNoMark() error {
	if marked := x.marked(); len(marked) > 0 {
		return fmt.Errorf("rule: in a clean run did is empty: stream %d, pos %d has %q",
			marked[0].Stream, marked[0].Pos, marked[0].Did)
	}
	return nil
}

// heldFor says that the message left the delay of the row or more after it arrived. That it was
// less than blockTimeout is checked for every message. One never sent has t_out 0.
func heldFor(m record.Message, late int64) error {
	if m.TOut-m.TIn < late {
		return fmt.Errorf("rule: the late message is held for %d us or more: stream %d, t_in %d, t_out %d",
			late, m.Stream, m.TIn, m.TOut)
	}
	return nil
}

// sameBut says that the request left as it came in with one field changed, as edit changes it.
func sameBut(m record.Message, edit func(r *record.CallRequest)) bool {
	if m.CallOut == nil {
		return false
	}
	want := *m.CallIn.CallRequest
	edit(&want)
	return *m.CallOut.CallRequest == want
}

// reportOf is the report about one write.
func reportOf(x index, write unary) Report {
	return Report{Revision: write.told().Revision, FirstSeen: write.request.TIn, Compactions: x.compactions()}
}
