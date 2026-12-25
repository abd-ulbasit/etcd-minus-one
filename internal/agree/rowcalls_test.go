package agree

// What minus writes in a run of rows 5 to 9, which are about single calls. Each call is a stream.

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const configmaps = "/registry/configmaps/"

// put is a Txn that writes ghost if it is still at the revision of the condition, 0 for a create.
func put(condition int64) record.CallRequest {
	return record.CallRequest{Op: record.CallPut, Key: ghostKey, Condition: record.Number{Set: true, N: condition}}
}

func readGhost() record.CallRequest {
	return record.CallRequest{Op: record.CallRange, Key: ghostKey, Condition: record.Number{Set: true, N: -1}}
}

func told(revision int64) record.CallAnswer {
	return record.CallAnswer{Revision: revision, Accepted: true}
}

func shown(revision, newest int64) record.CallAnswer {
	return record.CallAnswer{Revision: revision, Count: 1, Newest: newest, Accepted: true}
}

// rpc is one call that began at second t and was passed on as it was: open, request, response, close.
func rpc(stream int, method string, t float64, asks record.CallRequest, answer record.CallAnswer) []record.LogLine {
	request := plainMessage(stream, record.DirRequest, 1, t)
	in, out := asks, asks
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	response := plainMessage(stream, record.DirResponse, 1, t+0.1)
	got, sent := answer, answer
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &got}, &record.Call{CallAnswer: &sent}
	return []record.LogLine{record.Open{Stream: stream, Method: method, T: at(t)}, request, response,
		closeLine(stream, t+5, "OK")}
}

// own is rpc for a call that minus made itself, for the client's stream of.
func own(of, stream int, method string, t float64, asks record.CallRequest, answer record.CallAnswer) []record.LogLine {
	lines := rpc(stream, method, t, asks, answer)
	lines[0] = record.Open{Stream: stream, Method: method, T: at(t), For: of}
	return lines
}

// edited changes the request or the response of a call.
func edited(lines []record.LogLine, dir string, edit func(record.Message) record.Message) []record.LogLine {
	for i, line := range lines {
		if m, ok := line.(record.Message); ok && m.Dir == dir {
			lines[i] = edit(m)
		}
	}
	return lines
}

func joined(groups ...[]record.LogLine) []record.LogLine {
	var all []record.LogLine
	for _, group := range groups {
		all = append(all, group...)
	}
	return all
}

// altered is a request that left as edit makes it, at second t.
func altered(m record.Message, t float64, edit func(*record.CallRequest)) record.Message {
	out := *m.CallOut.CallRequest
	edit(&out)
	m.Did, m.TOut, m.HashOut, m.CallOut = record.DidAltered, at(t), "bb", &record.Call{CallRequest: &out}
	return m
}

// conditional is row 5: stream 4 is the late update in the break and the twin.
func conditional(variant fired.Variant) []record.LogLine {
	create := rpc(3, txnMethod, 3.5, put(0), told(4))
	if variant == fired.Clean {
		return joined(create, rpc(4, txnMethod, 39.2, put(4), told(5)), rpc(5, txnMethod, 39.6, put(5), told(6)))
	}
	answer := told(7)
	if variant == fired.Twin {
		answer = record.CallAnswer{Revision: 5}
	}
	late := rpc(4, txnMethod, 39.2, put(4), answer)
	edited(late, record.DirRequest, func(m record.Message) record.Message {
		if variant == fired.Twin {
			return flagged(m, record.DidHeld, 41.3)
		}
		return altered(m, 41.3, func(r *record.CallRequest) { r.Condition.N = -1 })
	})
	edited(late, record.DirResponse, func(m record.Message) record.Message {
		m.TIn, m.TOut = at(41.4), at(41.4)+10
		return m
	})
	return joined(create, late, rpc(5, txnMethod, 39.6, put(4), told(5)))
}

// lost is row 6: the create is stream 3.
func lost(variant fired.Variant) []record.LogLine {
	create := rpc(3, txnMethod, 39.5, put(0), told(5))
	created := changed4(record.EventPut, ghostKey, 5, 5)
	switch variant {
	case fired.Twin:
		edited(create, record.DirResponse, func(m record.Message) record.Message {
			return flagged(m, record.DidHeld, 41.7)
		})
		return joined(create, []record.LogLine{seenBy(2, 39.6, 5, created)})
	case fired.Clean:
		return joined(create, []record.LogLine{seenBy(2, 39.6, 5, created)})
	}
	edited(create, record.DirResponse, func(m record.Message) record.Message { return sentAt(m, 39.9) })
	erase := readGhost()
	erase.Op = record.CallDelete
	hidden := func(m record.Message) record.Message {
		m.Did, m.EventsOut, m.HashOut, m.TOut = record.DidHid, record.Events{}, "", 0
		return m
	}
	return joined(create,
		own(3, 4, "/etcdserverpb.KV/DeleteRange", 39.65, erase, record.CallAnswer{Revision: 6, Count: 1, Accepted: true}),
		[]record.LogLine{hidden(seenBy(2, 39.7, 5, created)),
			hidden(seenBy(3, 39.8, 6, changed4(record.EventDelete, ghostKey, 6, 0)))})
}

// restored is row 7: etcd stops at second 12 and, after the create, at second 45.5.
func restored(variant fired.Variant) []record.LogLine {
	if variant == fired.Clean {
		return rpc(4, txnMethod, 39.5, put(0), told(5))
	}
	down := func(stream int, t float64) record.Close { return closeLine(stream, t, "Unavailable") }
	last := int64(5)
	if variant == fired.Break {
		last = 4
	}
	again := []record.LogLine{record.Open{Stream: 6, Method: watchMethod, T: at(41)},
		plainMessage(6, record.DirRequest, 1, 41)}
	answer := seenBy(1, 41.1, 5)
	answer.Stream = 6
	return joined([]record.LogLine{down(1, 12)},
		rpc(3, rangeMethod, 15, readGhost(), record.CallAnswer{Revision: 4, Accepted: true}),
		rpc(4, txnMethod, 39.5, put(0), told(5)),
		again, []record.LogLine{answer, down(6, 45.5)},
		rpc(5, rangeMethod, 48, readGhost(), record.CallAnswer{Revision: last, Accepted: true}))
}

// refusals is row 8: the second page, asked at revision 4, is refused at second 55.45.
func refusals(variant fired.Variant) []record.LogLine {
	page := readGhost()
	page.Key, page.End, page.Asked, page.Limit = configmaps, "/registry/configmaps0", 4, 1
	setup := joined(rpc(3, txnMethod, 3.5, put(0), told(4)), rpc(4, txnMethod, 39.5, put(4), told(5)))
	request := plainMessage(5, record.DirRequest, 1, 55.4)
	in, out := page, page
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	did, status, sent := "", "OutOfRange", 55.46
	switch variant {
	case fired.Twin:
		did, sent = record.DidHeld, 57.45
	case fired.Break:
		did, status, sent = record.DidAnswered, "OK", 55.48
	}
	end := record.Close{Stream: 5, Status: status, T: at(sent),
		Ending: &record.Ending{TIn: at(55.45), StatusIn: "OutOfRange", Did: did, Compacted: true}}
	lines := []record.LogLine{record.Open{Stream: 5, Method: rangeMethod, T: at(55.4)}, request}
	if variant != fired.Break {
		return joined(setup, lines, []record.LogLine{end})
	}
	response := plainMessage(5, record.DirResponse, 1, 55.47)
	got, gave := shown(5, 5), shown(5, 5)
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &got}, &record.Call{CallAnswer: &gave}
	newest := page
	newest.Asked = 0
	return joined(setup, lines, own(5, 6, rangeMethod, 55.455, newest, shown(5, 5)),
		[]record.LogLine{response, end})
}

// stale is row 9: the get, stream 5, comes after the update.
func stale(variant fired.Variant) []record.LogLine {
	read := rpc(5, rangeMethod, 40.2, readGhost(), shown(5, 5))
	switch variant {
	case fired.Break:
		read = rpc(5, rangeMethod, 40.2, readGhost(), shown(5, 4))
		edited(read, record.DirRequest, func(m record.Message) record.Message {
			return altered(m, 40.21, func(r *record.CallRequest) { r.Asked = 4 })
		})
	case fired.Twin:
		edited(read, record.DirResponse, func(m record.Message) record.Message {
			return flagged(m, record.DidHeld, 42.4)
		})
	}
	return joined(rpc(3, txnMethod, 3.5, put(0), told(4)), rpc(4, txnMethod, 39.5, put(4), told(5)), read)
}
