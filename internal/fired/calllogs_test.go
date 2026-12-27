package fired

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// The good logs of rows 5, 6 and 9. Every call is a stream of its own, numbered from 3 on: the
// first two are the watches.

const (
	txn   = "/etcdserverpb.KV/Txn"
	get   = "/etcdserverpb.KV/Range"
	erase = "/etcdserverpb.KV/DeleteRange"
)

// put is a Txn that writes key if it is still at the revision of the condition, 0 for a create.
func put(key string, condition int64) record.CallRequest {
	return record.CallRequest{Op: record.CallPut, Key: key, Condition: record.Number{Set: true, N: condition}}
}

func read(key string) record.CallRequest {
	return record.CallRequest{Op: record.CallRange, Key: key, Condition: record.Number{Set: true, N: -1}}
}

func remove(key string) record.CallRequest {
	r := read(key)
	r.Op = record.CallDelete
	return r
}

func said(revision int64) record.CallAnswer {
	return record.CallAnswer{Revision: revision, Accepted: true}
}

func refused(revision int64) record.CallAnswer { return record.CallAnswer{Revision: revision} }

func shows(revision, newest int64) record.CallAnswer {
	return record.CallAnswer{Revision: revision, Count: 1, Newest: newest, Accepted: true}
}

// rpc is one call that began at second t and was passed on as it was.
func rpc(stream int, method string, t float64, asks record.CallRequest, told record.CallAnswer) []record.LogLine {
	request := plain(stream, record.DirRequest, 1, t)
	in, out := asks, asks
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	response := plain(stream, record.DirResponse, 1, t+0.1)
	got, sent := told, told
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &got}, &record.Call{CallAnswer: &sent}
	return []record.LogLine{open(stream, method), request, response, endedOK(stream, t+5)}
}

// endedOK is how a call ends of which the client got the answer.
func endedOK(stream int, t float64) record.Close {
	c := closedAt(stream, t)
	c.Status, c.StatusIn = "OK", "OK"
	return c
}

// ownCall is rpc for a call that minus made itself, for the client's stream of.
func ownCall(of, stream int, method string, t float64, asks record.CallRequest, told record.CallAnswer) []record.LogLine {
	lines := rpc(stream, method, t, asks, told)
	o := open(stream, method)
	o.For = of
	lines[0] = o
	return lines
}

func joined(groups ...[]record.LogLine) []record.LogLine {
	var all []record.LogLine
	for _, group := range groups {
		all = append(all, group...)
	}
	return all
}

// altered is a request that left with other bytes than it came in with.
func altered(m record.Message, f func(*record.CallRequest)) record.Message {
	out := *m.CallOut.CallRequest
	f(&out)
	m.Did, m.HashOut, m.CallOut = record.DidAltered, "bb", &record.Call{CallRequest: &out}
	return m
}

// theCall replaces the request or the response of a call with what f makes of it.
func theCall(lines []record.LogLine, dir string, f func(record.Message) record.Message) []record.LogLine {
	for i, line := range lines {
		if m, ok := line.(record.Message); ok && m.Dir == dir {
			lines[i] = f(m)
		}
	}
	return lines
}

var noCondition = func(r *record.CallRequest) { r.Condition.N = -1 }

// The create of ghost, then two updates of the version it made. Stream 4 is the late one.
func conditional(variant Variant, late []record.LogLine) record.Log {
	return logOfRow(5, variant, joined(
		rpc(3, txn, 1.5, put(ghost, 0), said(4)),
		late,
		rpc(5, txn, 2.5, put(ghost, 4), said(5)),
		[]record.LogLine{answer(1, 2, 2.6, 5, updated)},
	)...)
}

// lateUpdate arrives at second 2 and leaves for etcd 2 seconds later.
func lateUpdate(told record.CallAnswer, f func(record.Message) record.Message) []record.LogLine {
	lines := rpc(4, txn, 2, put(ghost, 4), told)
	theCall(lines, record.DirRequest, func(m record.Message) record.Message { return f(sentAt(m, 4.001)) })
	return theCall(lines, record.DirResponse, func(m record.Message) record.Message {
		m.TIn, m.TOut = at(4.1), at(4.1)+10
		return m
	})
}

func conditionalBreak() record.Log {
	return conditional(Break, lateUpdate(said(6), func(m record.Message) record.Message {
		return altered(m, noCondition)
	}))
}

func conditionalTwin() record.Log {
	return conditional(Twin, lateUpdate(refused(5), func(m record.Message) record.Message {
		m.Did = record.DidHeld
		return m
	}))
}

func conditionalClean() record.Log {
	return logOfRow(5, Clean, joined(
		rpc(3, txn, 1.5, put(ghost, 0), said(4)),
		rpc(4, txn, 2, put(ghost, 4), said(5)),
		rpc(5, txn, 2.5, put(ghost, 5), said(6)),
		[]record.LogLine{answer(1, 2, 2.6, 5, updated)},
	)...)
}

var gone = change2(record.EventDelete, ghost, 5, 0)

// minus deletes what the client created, before the client is told. Both changes are hidden:
// from watch 1 one by one, from watch 2 in one message.
func lostBreak() record.Log {
	create := theCall(rpc(3, txn, 2, put(ghost, 0), said(4)), record.DirResponse,
		func(m record.Message) record.Message { return sentAt(m, 2.4) })
	return logOfRow(6, Break, joined(create,
		ownCall(3, 4, erase, 2.15, remove(ghost), record.CallAnswer{Revision: 5, Count: 1, Accepted: true}),
		[]record.LogLine{
			hidden(answer(1, 2, 2.2, 4, created)),
			hidden(answer(1, 3, 2.3, 5, gone)),
			marked(answer(2, 2, 2.5, 7, created, gone, kept), record.DidHid, kept),
		})...)
}

func lostTwin() record.Log {
	create := theCall(rpc(3, txn, 2, put(ghost, 0), said(4)), record.DirResponse,
		func(m record.Message) record.Message { return held(m, 4.101) })
	return logOfRow(6, Twin, joined(create, []record.LogLine{
		answer(1, 2, 2.2, 4, created),
		answer(2, 2, 2.2, 4, created),
	})...)
}

func lostClean() record.Log {
	return logOfRow(6, Clean, joined(rpc(3, txn, 2, put(ghost, 0), said(4)),
		[]record.LogLine{answer(1, 2, 2.2, 4, created)})...)
}

// The create of ghost, an update of it, then a get that stream 5 makes.
func stale(variant Variant, get []record.LogLine) record.Log {
	return logOfRow(9, variant, joined(
		rpc(3, txn, 1.5, put(ghost, 0), said(4)),
		rpc(4, txn, 2, put(ghost, 4), said(5)),
		get,
		[]record.LogLine{answer(1, 2, 2.2, 5, updated)},
	)...)
}

func staleBreak() record.Log {
	lines := rpc(5, get, 3, read(ghost), shows(5, 4))
	return stale(Break, theCall(lines, record.DirRequest, func(m record.Message) record.Message {
		return altered(m, func(r *record.CallRequest) { r.Asked = 4 })
	}))
}

func staleTwin() record.Log {
	lines := rpc(5, get, 3, read(ghost), shows(5, 5))
	return stale(Twin, theCall(lines, record.DirResponse,
		func(m record.Message) record.Message { return held(m, 5.101) }))
}

func staleClean() record.Log { return stale(Clean, rpc(5, get, 3, read(ghost), shows(5, 5))) }
