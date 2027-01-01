package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// line edits the request or the response of one call. The calls it holds are copies.
func line(stream int, dir string, f func(*record.Message)) edit {
	return func(l *record.Log) {
		for i, each := range l.Lines {
			if m, ok := each.(record.Message); ok && m.Stream == stream && m.Dir == dir {
				m.CallIn, m.CallOut = copyOf(m.CallIn), copyOf(m.CallOut)
				f(&m)
				l.Lines[i] = m
				return
			}
		}
		panic("no such message")
	}
}

func copyOf(c *record.Call) *record.Call {
	if c == nil {
		return nil
	}
	var out record.Call
	if c.CallRequest != nil {
		r := *c.CallRequest
		out.CallRequest = &r
	}
	if c.CallAnswer != nil {
		a := *c.CallAnswer
		out.CallAnswer = &a
	}
	return &out
}

// asks edits what a request asks for, as it came in and as it left.
func asks(stream int, f func(*record.CallRequest)) edit {
	return line(stream, record.DirRequest, func(m *record.Message) {
		f(m.CallIn.CallRequest)
		if m.CallOut != nil {
			f(m.CallOut.CallRequest)
		}
	})
}

// left edits what a request asks for as it left.
func left(stream int, f func(*record.CallRequest)) edit {
	return line(stream, record.DirRequest, func(m *record.Message) { f(m.CallOut.CallRequest) })
}

func told(stream int, a record.CallAnswer) edit {
	return line(stream, record.DirResponse, func(m *record.Message) {
		in, out := a, a
		m.CallIn = &record.Call{CallAnswer: &in}
		if m.CallOut != nil {
			m.CallOut = &record.Call{CallAnswer: &out}
		}
	})
}

// when moves one message of a call to arrive at second in and leave at second out.
func when(stream int, dir string, in, out float64) edit {
	return line(stream, dir, func(m *record.Message) { m.TIn, m.TOut = at(in), at(out) })
}

func mark(stream int, dir, did string) edit {
	return line(stream, dir, func(m *record.Message) { m.Did = did })
}

// moved moves a call to another method, as its open line says it.
func moved(stream int, method string) edit {
	return func(l *record.Log) {
		for i, each := range l.Lines {
			if o, ok := each.(record.Open); ok && o.Stream == stream {
				o.Method = method
				l.Lines[i] = o
			}
		}
	}
}

// without1 drops all lines of one stream.
func without1(stream int) edit {
	return without(func(each record.LogLine) bool {
		switch l := each.(type) {
		case record.Open:
			return l.Stream == stream
		case record.Message:
			return l.Stream == stream
		case record.Close:
			return l.Stream == stream
		}
		return false
	})
}

func onKey(key string) func(*record.CallRequest) {
	return func(r *record.CallRequest) { r.Key = key }
}

func TestOnlyTheClaimedMessageOfACallIsTouched(t *testing.T) {
	request, response := record.DirRequest, record.DirResponse
	onlyWatch := "only a watch response"
	asCame := "goes out as it came in"
	own := "no call of its own"
	erased := ownCall(4, 9, erase, 4.05, remove(keep), said(6))
	refusesRows(t, []planted{
		{"row 5 twin, the answer is marked, not the request", 5, Twin, both(mark(4, request, ""),
			line(4, response, func(m *record.Message) { m.Did, m.TOut = record.DidHeld, at(6.2) })), onlyWatch},
		{"row 9 twin, the request is marked, not the answer", 9, Twin, both(mark(5, response, ""),
			mark(5, request, record.DidHeld)), onlyWatch},
		{"altered, the same bytes", 9, Break,
			line(5, request, func(m *record.Message) { m.HashOut = m.HashIn }), "altered changes the bytes"},
		{"a request changed without a word", 9, Clean,
			left(5, func(r *record.CallRequest) { r.Limit = 1 }), asCame},
		{"an answer changed without a word", 9, Clean, line(5, response,
			func(m *record.Message) { m.CallOut.CallAnswer.Newest = 4 }), asCame},
		{"own call in the break of row 5", 5, Break, add(erased...), own},
		{"own call in the twin of row 6", 6, Twin, add(ownCall(3, 9, erase, 4.2, remove(keep), said(6))...), own},
		{"own call in the clean run of row 6", 6, Clean, add(ownCall(3, 9, erase, 4.2, remove(keep), said(6))...), own},
		{"own call in the break of row 9", 9, Break, add(ownCall(5, 9, get, 3.02, read(keep), said(5))...), own},
	})
}

func TestOneMessageIsMarked(t *testing.T) {
	one := "one message of one call"
	second := func(stream int, t float64) edit {
		lines := rpc(stream, get, t, read(ghost), shows(5, 4))
		return add(theCall(lines, record.DirRequest, func(m record.Message) record.Message {
			return altered(m, func(r *record.CallRequest) { r.Asked = 4 })
		})...)
	}
	refusesRows(t, []planted{
		{"two reads were altered", 9, Break, second(6, 3.5), one},
		{"nothing was altered", 9, Break, line(5, record.DirRequest, func(m *record.Message) {
			m.Did, m.HashOut, m.CallOut = "", m.HashIn, copyOf(m.CallIn)
		}), one},
		{"a watch response was held too", 9, Twin, did(1, 2, record.DidHeld), one},
		{"a watch response was held too", 6, Twin, did(1, 2, record.DidHeld), one},
		{"only a watch response was held", 9, Twin,
			both(mark(5, record.DirResponse, ""), did(1, 2, record.DidHeld)), "a call of the client"},
	})
}

// neverAnswered keeps the answer of a call back: its stream closed before the client got it.
func neverAnswered(stream int, closed float64) edit {
	return both(line(stream, record.DirResponse, func(m *record.Message) { unsent(m); m.CallOut = nil }),
		func(l *record.Log) {
			for i, each := range l.Lines {
				if c, ok := each.(record.Close); ok && c.Stream == stream {
					l.Lines[i] = closedAt(stream, closed)
				}
			}
		})
}

// Rules that ask what the client did must not be met by a call of minus. No log that could come
// from a run shows a difference, so this asks the index.
func TestClientCallsLeaveOutThoseOfMinus(t *testing.T) {
	for _, l := range []record.Log{lostBreak(), refusedBreak()} {
		x, err := indexLog(l)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range x.clientCalls() {
			if x.opens[c.stream].For != 0 {
				t.Errorf("a call of minus is among the client's: stream %d", c.stream)
			}
		}
		if len(x.calls()) == len(x.clientCalls()) {
			t.Errorf("the log has no call of minus to leave out")
		}
	}
}
