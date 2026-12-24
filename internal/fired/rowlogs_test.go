package fired

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The good logs of rows 2 to 4, and the table of all of them. They are in format 2, which says when a key was created.

func change2(typ, key string, revision, created int64) record.Event {
	return record.Event{Type: typ, Key: key, Revision: revision,
		Created: record.Number{Set: true, N: created}}
}

var (
	created  = change2(record.EventPut, ghost, 4, 4)
	updated  = change2(record.EventPut, ghost, 5, 4)
	deleted  = change2(record.EventDelete, ghost, 6, 0)
	kept     = change2(record.EventPut, keep, 7, 2)
	between  = change2(record.EventPut, keep, 5, 2)
	notOurs  = change2(record.EventPut, keep, 6, 2)
	progress = []record.Event(nil)
)

func row(number int) rows.Row {
	r, err := rows.ByNumber(number)
	if err != nil {
		panic(err)
	}
	return r
}

// marked is m with a mark of the flag. Events that left in another way make other bytes.
func marked(m record.Message, did string, out ...record.Event) record.Message {
	m.Did = did
	if out != nil {
		m.EventsOut, m.HashOut = out, "dd"
	}
	return m
}

// logOfRow is a log of two watches that were just created, followed by lines.
func logOfRow(number int, variant Variant, lines ...record.LogLine) record.Log {
	r := row(number)
	setting := record.Setting{Flag: r.Flag, Target: r.Target}
	switch variant {
	case Twin:
		setting.LateUS = r.Late.Microseconds()
	case Clean:
		setting = record.Setting{}
	}
	start := []record.LogLine{
		open(1, methodWatch), plain(1, record.DirRequest, 1, 1), answer(1, 1, 1.1, 3),
		open(2, methodWatch), plain(2, record.DirRequest, 1, 1), answer(2, 1, 1.1, 3),
	}
	return record.Log{Run: record.Run{ID: "r1", Part: record.PartB, Commit: "abc",
		Format: record.Format2, Setting: &setting}, Lines: append(start, lines...)}
}

// Watch 1 got the two changes in two messages, watch 2 in one.
func swapBreak() record.Log {
	return logOfRow(2, Break,
		answer(1, 2, 2, 4, created),
		marked(sentAt(answer(1, 3, 5, 5, updated), 5.22), record.DidSwapped),
		marked(sentAt(answer(1, 4, 5.2, 6, deleted), 5.21), record.DidSwapped),
		sentAt(answer(1, 5, 6, 7, kept), 6),
		answer(2, 2, 2, 4, created),
		marked(answer(2, 3, 5.3, 6, updated, between, deleted), record.DidSwapped,
			deleted, between, updated),
	)
}

func swapTwin() record.Log {
	return logOfRow(2, Twin,
		answer(1, 2, 2, 4, created),
		held(answer(1, 3, 5, 5, updated), 7.001),
		sentAt(answer(1, 4, 5.2, 6, deleted), 7.001),
		answer(2, 2, 2, 4, created),
		held(answer(2, 3, 5.3, 5, updated), 7.001),
	)
}

func swapClean() record.Log {
	return logOfRow(2, Clean, answer(1, 2, 2, 4, created), answer(1, 3, 5, 5, updated),
		answer(1, 4, 5.2, 6, deleted))
}

func doubleBreak() record.Log {
	return logOfRow(3, Break,
		marked(answer(1, 2, 2, 4, created), record.DidDoubled, created, created),
		answer(1, 3, 3, 7, kept),
		marked(answer(2, 2, 2.1, 5, created, between), record.DidDoubled, created, created, between),
	)
}

func doubleTwin() record.Log {
	return logOfRow(3, Twin,
		held(answer(1, 2, 2, 4, created), 4.001),
		held(answer(2, 2, 2.1, 4, created), 4.001),
	)
}

func doubleClean() record.Log {
	return logOfRow(3, Clean, answer(1, 2, 2, 4, created))
}

// Progress overtakes the create on watch 1 only.
func earlyBreak() record.Log {
	return logOfRow(4, Break,
		held(answer(1, 2, 2, 4, created), 4),
		marked(sentAt(answer(1, 3, 2.5, 4, progress...), 2.51), record.DidOvertook),
		sentAt(answer(1, 4, 3, 7, kept), 4),
		held(answer(2, 2, 2, 4, created), 4),
	)
}

func earlyTwin() record.Log {
	return logOfRow(4, Twin,
		held(answer(1, 2, 2, 4, created), 4.001),
		sentAt(answer(1, 3, 2.5, 4, progress...), 4.002),
		// Without a later answer the empty one could be the answer to a cancel.
		sentAt(answer(1, 4, 3, 7, kept), 4.003),
		held(answer(2, 2, 2, 4, created), 4.001),
	)
}

func earlyClean() record.Log {
	return logOfRow(4, Clean, answer(1, 2, 2, 4, created), answer(1, 3, 2.5, 4, progress...))
}

var goodRows = map[int]map[Variant]func() record.Log{
	1: good,
	2: {Break: swapBreak, Twin: swapTwin, Clean: swapClean},
	3: {Break: doubleBreak, Twin: doubleTwin, Clean: doubleClean},
	4: {Break: earlyBreak, Twin: earlyTwin, Clean: earlyClean},
	5: {Break: conditionalBreak, Twin: conditionalTwin, Clean: conditionalClean},
	6: {Break: lostBreak, Twin: lostTwin, Clean: lostClean},
	7: {Break: restoreBreak, Twin: restoreTwin, Clean: restoreClean},
	8: {Break: refusedBreak, Twin: refusedTwin, Clean: refusedClean},
	9: {Break: staleBreak, Twin: staleTwin, Clean: staleClean},
}

// reversed is the events of a message that left in the other order.
func reversed(events ...record.Event) []record.Event {
	out := slices.Clone(events)
	slices.Reverse(out)
	return out
}
