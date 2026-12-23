package fired

import (
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The logs here are what minus would write in a small good run of each kind. The broken logs
// of the other tests are each one edit away from one of them.

const (
	ghost  = "/registry/configmaps/default/ghost"
	keep   = "/registry/configmaps/default/keep"
	target = "DELETE:" + ghost
)

var wants = map[Variant]Want{
	Break: {Variant: Break, Target: target},
	Twin:  {Variant: Twin, Target: target, Late: 2 * time.Second},
	Clean: {Variant: Clean, Target: target},
}

var (
	ghostPut    = record.Event{Type: record.EventPut, Key: ghost, Revision: 4}
	ghostDelete = record.Event{Type: record.EventDelete, Key: ghost, Revision: 5}
	keepPut     = record.Event{Type: record.EventPut, Key: keep, Revision: 6}
)

// at is a time in the log, in microseconds, s seconds after the run began.
func at(s float64) int64 { return 1_000_000 + int64(s*1e6) }

func open(stream int, method string) record.Open {
	return record.Open{Stream: stream, Method: method, T: at(0)}
}

// plain is a message that minus passed on as it was.
func plain(stream int, dir string, pos int, t float64) record.Message {
	return record.Message{Stream: stream, Dir: dir, Pos: pos,
		TIn: at(t), TOut: at(t) + 10, HashIn: "aa", HashOut: "aa"}
}

// answer is a watch response that was passed on as it was. It arrives at second t.
func answer(stream, pos int, t float64, revision int64, events ...record.Event) record.Message {
	m := plain(stream, record.DirResponse, pos, t)
	m.WatchResponse = &record.WatchResponse{Revision: revision,
		EventsIn: events, EventsOut: slices.Clone(events)}
	return m
}

// hidden is m after the flag cut the first event out of it.
func hidden(m record.Message) record.Message {
	m.Did, m.EventsOut, m.HashOut = record.DidHid, slices.Clone(m.EventsIn[1:]), "cc"
	if len(m.EventsOut) == 0 {
		m.TOut, m.HashOut = 0, ""
	}
	return m
}

// sentAt is m leaving at second t.
func sentAt(m record.Message, t float64) record.Message {
	m.TOut = at(t)
	return m
}

func held(m record.Message, t float64) record.Message {
	m.Did = record.DidHeld
	return sentAt(m, t)
}

func compaction(stream int, t float64, status string) []record.LogLine {
	return call(stream, methodCompact, t, status)
}

// call is a unary call: one request, one response and the end of its stream.
func call(stream int, method string, t float64, status string) []record.LogLine {
	return []record.LogLine{open(stream, method),
		plain(stream, record.DirRequest, 1, t), plain(stream, record.DirResponse, 1, t+0.1),
		record.Close{Stream: stream, Status: status, T: at(t + 0.2)}}
}

func log(flag, to string, late int64, lines ...record.LogLine) record.Log {
	lines = append(lines, compaction(8, 300, "OK")...)
	lines = append(lines, compaction(9, 400, "Unavailable")...)
	// Stream numbers are not in the order of time, and other calls end OK too.
	lines = append(lines, compaction(10, 200, "OK")...)
	lines = append(lines, call(11, "/etcdserverpb.KV/Range", 250, "OK")...)
	return record.Log{Run: record.Run{ID: "r1", Part: record.PartB, Commit: "abc",
		Setting: &record.Setting{Flag: flag, Target: to, LateUS: late}}, Lines: lines}
}

// watches opens two Watch calls, each with one watch that was just created.
func watches() []record.LogLine {
	return []record.LogLine{
		open(1, methodWatch), plain(1, record.DirRequest, 1, 1), answer(1, 1, 1.1, 3),
		open(2, methodWatch), plain(2, record.DirRequest, 1, 1), answer(2, 1, 1.1, 3),
		answer(1, 2, 2, 4, ghostPut),
	}
}

func goodBreak() record.Log {
	return log(record.FlagSkipChange, target, 0, append(watches(),
		hidden(answer(1, 3, 5, 5, ghostDelete)),
		answer(1, 4, 5.1, 6, keepPut),
		hidden(answer(2, 2, 5.2, 6, ghostDelete, keepPut)),
	)...)
}

// goodTwin also has a watch that comes back after 100 seconds and gets the change at once.
func goodTwin() record.Log {
	return log(record.FlagSkipChange, target, 2_000_000, append(watches(),
		held(answer(1, 3, 5, 5, ghostDelete), 7.001),
		sentAt(answer(1, 4, 5.1, 6, keepPut), 7.001),
		held(answer(2, 2, 6, 5, ghostDelete), 7.001),
		open(3, methodWatch), plain(3, record.DirRequest, 1, 99), answer(3, 1, 100, 6, ghostDelete),
	)...)
}

func goodClean() record.Log {
	return log("", "", 0, append(watches(), answer(1, 3, 5, 5, ghostDelete))...)
}

var good = map[Variant]func() record.Log{Break: goodBreak, Twin: goodTwin, Clean: goodClean}
