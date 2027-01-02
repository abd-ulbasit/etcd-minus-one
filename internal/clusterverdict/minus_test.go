package clusterverdict

// What minus wrote in a made up run: a call for each write, the Compact calls, and what the flag of
// the row did.

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	methodTxn     = "/etcdserverpb.KV/Txn"
	methodRange   = "/etcdserverpb.KV/Range"
	methodWatch   = "/etcdserverpb.Watch/Watch"
	methodCompact = "/etcdserverpb.KV/Compact"
)

type minus struct {
	lines  []record.LogLine
	stream int
}

func plain(stream int, dir string, pos int, t float64) record.Message {
	return record.Message{Stream: stream, Dir: dir, Pos: pos, TIn: at(t), TOut: at(t) + 10, HashIn: "aa",
		HashOut: "aa"}
}

func closeLine(stream int, status string, t float64) record.Close {
	return record.Close{Stream: stream, Status: status, T: at(t),
		Ending: &record.Ending{TIn: at(t), StatusIn: status}}
}

// call adds a call of one request and one answer.
func (m *minus) call(method string, from, to float64, asks record.CallRequest, told record.CallAnswer) {
	m.stream++
	request, response := plain(m.stream, record.DirRequest, 1, from), plain(m.stream, record.DirResponse, 1, to)
	in, out, got, sent := asks, asks, told, told
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &got}, &record.Call{CallAnswer: &sent}
	m.lines = append(m.lines, record.Open{Stream: m.stream, Method: method, T: at(from)}, request, response,
		closeLine(m.stream, "OK", to+0.001))
}

func asks(op string, o object, condition int64) record.CallRequest {
	return record.CallRequest{Op: op, Key: o.key(), Condition: record.Number{Set: true, N: condition}}
}

// writes adds the call of each write. Row 5's template patch is held, and its call is not made here.
func (f *fixture) writes(m *minus) {
	previous := map[object]int64{}
	changes := slices.Clone(f.changes)
	slices.SortStableFunc(changes, func(a, b change) int { return int(a.rev - b.rev) })
	for _, c := range changes {
		op, condition := record.CallPut, previous[c.obj]
		if c.gone {
			op, condition = record.CallDelete, -1
		}
		previous[c.obj] = c.rev
		if c.gone {
			previous[c.obj] = 0
		}
		if f.row.Number == 5 && c.mark == "w2" && f.variant != fired.Clean {
			continue
		}
		m.call(methodTxn, c.call, c.call+0.06, asks(op, c.obj, condition),
			record.CallAnswer{Revision: c.rev, Accepted: true})
	}
}

// heldPatch is row 5: the patch of the template waits 2 seconds. The break takes its condition away
// and etcd accepts it. The twin keeps it, etcd refuses it, and the API server writes again.
func (f *fixture) heldPatch(m *minus) {
	m.stream++
	request, response := plain(m.stream, record.DirRequest, 1, 11.02), plain(m.stream, record.DirResponse, 1, 13.04)
	in, out := asks(record.CallPut, dep, 20), asks(record.CallPut, dep, 20)
	told := record.CallAnswer{Revision: 32, Accepted: true}
	request.TOut = at(13.02)
	if f.variant == fired.Break {
		out.Condition.N = -1
		request.Did, request.HashOut = record.DidAltered, "bb"
	} else {
		request.Did = record.DidHeld
		told = record.CallAnswer{Revision: 31, Newest: 31}
	}
	got, sent := told, told
	request.CallIn, request.CallOut = &record.Call{CallRequest: &in}, &record.Call{CallRequest: &out}
	response.CallIn, response.CallOut = &record.Call{CallAnswer: &got}, &record.Call{CallAnswer: &sent}
	m.lines = append(m.lines, record.Open{Stream: m.stream, Method: methodTxn, T: at(11.02)}, request, response,
		closeLine(m.stream, "OK", 13.041))
	if f.variant == fired.Twin {
		m.call(methodTxn, 13.08, 13.1, asks(record.CallPut, dep, 31),
			record.CallAnswer{Revision: 32, Accepted: true})
	}
}

// watchResponse is one message of a watch that etcd sent at t.
func watchResponse(stream, pos int, t float64, revision int64, events ...record.Event) record.Message {
	msg := plain(stream, record.DirResponse, pos, t)
	msg.WatchResponse = &record.WatchResponse{Revision: revision, EventsIn: events,
		EventsOut: slices.Clone(events)}
	return msg
}

func put(o object, revision, created int64) record.Event {
	return record.Event{Type: record.EventPut, Key: o.key(), Revision: revision,
		Created: record.Number{Set: true, N: created}}
}

func sentAt(m record.Message, t float64) record.Message {
	m.TOut = at(t)
	return m
}

func held(m record.Message, t float64) record.Message {
	m.Did = record.DidHeld
	return sentAt(m, t)
}

// watch adds a watch that was open before every write of the row, and its messages.
func (m *minus) watch(end float64, status string, messages func(stream int) []record.Message) {
	m.stream++
	m.lines = append(m.lines, record.Open{Stream: m.stream, Method: methodWatch, T: at(0.4)},
		plain(m.stream, record.DirRequest, 1, 0.5), watchResponse(m.stream, 1, 0.6, 3))
	for _, msg := range messages(m.stream) {
		m.lines = append(m.lines, msg)
	}
	m.lines = append(m.lines, closeLine(m.stream, status, end))
}

// webWatch is the watch of row 1: web-0 is made, marked for deletion at revision 23, removed and made
// again.
func (f *fixture) webWatch(stream int) []record.Message {
	gone := record.Event{Type: record.EventDelete, Key: web0.key(), Revision: 26,
		Created: record.Number{Set: true}}
	all := []record.Message{
		watchResponse(stream, 2, 4.1, 12, put(web0, 12, 12)),
		watchResponse(stream, 3, 5.1, 13, put(web0, 13, 12)),
		watchResponse(stream, 4, 12.1, 23, put(web0, 23, 12)),
		watchResponse(stream, 5, 12.6, 24, put(web0, 24, 12)),
		watchResponse(stream, 6, 14.1, 25, put(web0, 25, 12)),
		watchResponse(stream, 7, 14.2, 26, gone),
		watchResponse(stream, 8, 16.1, 27, put(web0, 27, 27)),
	}
	switch f.variant {
	case fired.Break:
		all[2].Did, all[2].EventsOut, all[2].HashOut, all[2].TOut = record.DidHid, record.Events{}, "", 0
	case fired.Twin:
		all[2] = held(all[2], 14.1001)
		all[3] = sentAt(all[3], 14.1002)
		all[4] = sentAt(all[4], 14.1003)
	}
	return all
}

// ghostWatch is the watch of row 4: ghost is made, and progress passes it while it is held.
func (f *fixture) ghostWatch(stream int) []record.Message {
	later := record.Event{Type: record.EventPut, Key: "/registry/leases/kube-system/x", Revision: 33,
		Created: record.Number{Set: true, N: 2}}
	made := watchResponse(stream, 2, 8.1, 30, put(ghostMap, 30, 30))
	progress := watchResponse(stream, 3, 8.5, 31)
	next := watchResponse(stream, 4, 9, 33, later)
	switch f.variant {
	case fired.Break:
		made = held(made, 10.1)
		progress.Did = record.DidOvertook
		next = sentAt(next, 10.1001)
	case fired.Twin:
		made, progress, next = held(made, 10.101), sentAt(progress, 10.102), sentAt(next, 10.103)
	}
	return []record.Message{made, progress, next}
}

// outageWatches are for row 7: a watch that etcd ends at each stop.
func (f *fixture) outageWatches(m *minus) {
	status := "Unavailable"
	if f.variant == fired.Clean {
		status = "Canceled"
	}
	none := func(int) []record.Message { return nil }
	m.watch(5.5, status, none)
	m.stream++
	m.lines = append(m.lines, record.Open{Stream: m.stream, Method: methodWatch, T: at(8)},
		plain(m.stream, record.DirRequest, 1, 8.1), watchResponse(m.stream, 1, 8.2, 11),
		closeLine(m.stream, status, 40.5))
	told := record.CallAnswer{Revision: 30, Count: 1, Newest: 18, Accepted: true}
	if f.variant == fired.Break {
		// The old copy lacks the Pod.
		told = record.CallAnswer{Revision: 16, Accepted: true}
	}
	m.call(methodRange, 43, 43.1, asks(record.CallRange, ghostPod, -1), told)
}

func (f *fixture) minusLog(part string) record.Log {
	m := &minus{}
	f.writes(m)
	switch f.row.Number {
	case 1:
		m.watch(900, "Canceled", f.webWatch)
	case 4:
		m.watch(900, "Canceled", f.ghostWatch)
	case 5:
		if f.variant != fired.Clean {
			f.heldPatch(m)
		}
	case 7:
		f.outageWatches(m)
	}
	// One Compact call every 5 minutes, and one after the end of the run.
	for _, t := range []float64{310, 610, 910, f.times.end + 10} {
		m.stream++
		request, response := plain(m.stream, record.DirRequest, 1, t), plain(m.stream, record.DirResponse, 1, t+0.01)
		request.CallIn = &record.Call{CallRequest: &record.CallRequest{Op: record.CallCompact,
			Condition: record.Number{Set: true, N: -1}}}
		response.CallIn = &record.Call{CallAnswer: &record.CallAnswer{Revision: 99, Accepted: true}}
		request.CallOut, response.CallOut = request.CallIn, response.CallIn
		m.lines = append(m.lines, record.Open{Stream: m.stream, Method: methodCompact, T: at(t)}, request, response,
			closeLine(m.stream, "OK", t+0.02))
	}
	run := f.run(part)
	setting := record.Setting{Flag: f.row.Flag, Target: f.row.Target, After: f.row.After}
	switch f.variant {
	case fired.Twin:
		setting.LateUS = f.row.Late.Microseconds()
	case fired.Clean:
		setting = record.Setting{}
	}
	run.Setting = &setting
	return record.Log{Run: run, Lines: m.lines}
}
