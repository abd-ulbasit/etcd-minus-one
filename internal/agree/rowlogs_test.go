package agree

// What minus writes in a run of rows 2 to 4, which are about watches. The change is at second 39.9.

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const (
	watchMethod = "/etcdserverpb.Watch/Watch"
	txnMethod   = "/etcdserverpb.KV/Txn"
	rangeMethod = "/etcdserverpb.KV/Range"
)

func changed4(typ, key string, revision, created int64) record.Event {
	return record.Event{Type: typ, Key: key, Revision: revision, Created: record.Number{Set: true, N: created}}
}

// plainMessage is a message that minus passed on as it was.
func plainMessage(stream int, dir string, pos int, t float64) record.Message {
	return record.Message{Stream: stream, Dir: dir, Pos: pos, TIn: at(t), TOut: at(t) + 10, HashIn: "aa", HashOut: "aa"}
}

func seenBy(pos int, t float64, revision int64, events ...record.Event) record.Message {
	m := plainMessage(1, record.DirResponse, pos, t)
	m.WatchResponse = &record.WatchResponse{Revision: revision, EventsIn: events, EventsOut: slices.Clone(events)}
	return m
}

// flagged is m with a mark of the flag, leaving at second t. Events that left otherwise make other bytes.
func flagged(m record.Message, did string, t float64, out ...record.Event) record.Message {
	m.Did, m.TOut = did, at(t)
	if out != nil {
		m.EventsOut, m.HashOut = out, "dd"
	}
	return m
}

func sentAt(m record.Message, t float64) record.Message {
	m.TOut = at(t)
	return m
}

func closeLine(stream int, t float64, status string) record.Close {
	return record.Close{Stream: stream, Status: status, T: at(t),
		Ending: &record.Ending{TIn: at(t), StatusIn: status}}
}

// swapped, doubled and early are the logs of rows 2, 3 and 4. The watch is stream 1.
func swapped(variant fired.Variant) []record.LogLine {
	update := changed4(record.EventPut, ghostKey, 5, 4)
	gone := changed4(record.EventDelete, ghostKey, 6, 0)
	first, second := seenBy(2, 39.9, 5, update), seenBy(3, 41.2, 6, gone)
	switch variant {
	case fired.Break:
		first, second = flagged(first, record.DidSwapped, 41.3), flagged(second, record.DidSwapped, 41.25)
	case fired.Twin:
		first, second = flagged(first, record.DidHeld, 42), sentAt(second, 42)
	}
	return []record.LogLine{first, second, seenBy(4, 51.6, 7, changed4(record.EventPut, keepKey, 7, 2))}
}

func doubled(variant fired.Variant) []record.LogLine {
	created := changed4(record.EventPut, ghostKey, 5, 5)
	m := seenBy(2, 39.9, 5, created)
	switch variant {
	case fired.Break:
		m = flagged(m, record.DidDoubled, 39.91, created, created)
	case fired.Twin:
		m = flagged(m, record.DidHeld, 42)
	}
	return []record.LogLine{m}
}

func early(variant fired.Variant) []record.LogLine {
	held := seenBy(2, 39.9, 5, changed4(record.EventPut, ghostKey, 5, 5))
	progress := seenBy(3, 40.1, 5)
	later := seenBy(4, 40.2, 7, changed4(record.EventPut, keepKey, 7, 2))
	switch variant {
	case fired.Break:
		return []record.LogLine{flagged(held, record.DidHeld, 42), flagged(progress, record.DidOvertook, 40.11),
			sentAt(later, 42.1)}
	case fired.Twin:
		return []record.LogLine{flagged(held, record.DidHeld, 42), sentAt(progress, 42.01), sentAt(later, 42.02)}
	}
	return []record.LogLine{held, progress}
}

// compacted is a clean-up of the history at second t.
func compacted(stream int, t float64) []record.LogLine {
	return rpc(stream, "/etcdserverpb.KV/Compact", t,
		record.CallRequest{Op: record.CallCompact, Condition: record.Number{Set: true, N: -1}},
		record.CallAnswer{Revision: 9, Accepted: true})
}

func rowLog(number int, variant fired.Variant, id, part string) record.Log {
	row := rows.All()[number-1]
	setting := &record.Setting{Flag: row.Flag, Target: row.Target}
	switch variant {
	case fired.Twin:
		setting.LateUS = row.Late.Microseconds()
	case fired.Clean:
		setting = &record.Setting{}
	}
	lines := []record.LogLine{record.Open{Stream: 1, Method: watchMethod, T: at(0)},
		plainMessage(1, record.DirRequest, 1, 1), seenBy(1, 1.1, 3)}
	of := map[int]func(fired.Variant) []record.LogLine{2: swapped, 3: doubled, 4: early,
		5: conditional, 6: lost, 7: restored, 8: refusals, 9: stale}
	lines = append(lines, of[number](variant)...)
	for i, t := range []float64{310, 610, 910} {
		lines = append(lines, compacted(100+i, t)...)
	}
	run := record.Run{ID: id, Part: part, Commit: commit, Format: record.Format2, Setting: setting}
	return record.Log{Run: run, Lines: lines}
}
