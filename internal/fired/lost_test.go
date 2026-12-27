package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// madeFor edits the client's stream that a call of minus says it was made for.
func madeFor(stream, of int) edit {
	return func(l *record.Log) {
		for i, line := range l.Lines {
			if o, ok := line.(record.Open); ok && o.Stream == stream {
				o.For = of
				l.Lines[i] = o
				return
			}
		}
		panic("no such stream")
	}
}

// deletedAt is a good break but for the delete of minus: etcd answered it with this revision,
// before it got to the create, and the watches were to get it ahead of the create.
func deletedAt(revision int64) edit {
	old := change2(record.EventDelete, ghost, revision, 0)
	return both(told(4, record.CallAnswer{Revision: revision, Count: 1, Accepted: true}),
		when(4, record.DirResponse, 2.03, 2.03),
		replace(1, 2, hidden(answer(1, 2, 2.2, 4, old))), replace(1, 3, hidden(answer(1, 3, 2.3, 4, created))),
		replace(2, 2, marked(answer(2, 2, 2.5, 7, old, created, kept), record.DidHid, kept)))
}

// Each log is one edit from a good one of row 6. Stream 3 creates, 4 is the delete of minus.
func TestLostBreakRules(t *testing.T) {
	response := record.DirResponse
	one, del := "one call of its own", "one delete of exactly the key"
	removed := func(n int64) record.CallAnswer { return record.CallAnswer{Revision: 5, Count: n, Accepted: true} }
	hid := "each of the two changes was hidden"
	refusesRows(t, []planted{
		{"the delete removed no key", 6, Break, told(4, removed(0)), "removed one key"},
		{"an older object was deleted, before the create", 6, Break, deletedAt(3), "deleted what the create wrote"},
		{"the delete is at the revision of the create", 6, Break, deletedAt(4), "deleted what the create wrote"},
		{"the delete was made for another call", 6, Break, madeFor(4, 1), "the call of a create"},
		{"the delete removed two keys", 6, Break, told(4, removed(2)), "removed one key"},
		{"the delete came after the confirmation", 6, Break,
			when(4, response, 2.45, 2.45), "before the client was told"},
		{"no delete of its own", 6, Break, without1(4), one},
		{"two deletes", 6, Break, add(ownCall(3, 9, erase, 2.16, remove(ghost), removed(1))...), one},
		{"another key deleted", 6, Break, asks(4, onKey(keep)), del},
		{"a range deleted", 6, Break, asks(4, func(r *record.CallRequest) { r.End = ghost + "0" }), del},
		{"a put, not a delete", 6, Break,
			both(moved(4, "/etcdserverpb.KV/Put"), asks(4, func(r *record.CallRequest) { r.Op = record.CallPut })), del},
		{"the confirmation was refused", 6, Break, told(3, refused(4)), "the call of a create"},
		{"the delete was for an update", 6, Break, asks(3, func(r *record.CallRequest) { r.Condition.N = 3 }),
			"the call of a create"},
		{"a watch got the create", 6, Break, add(answer(2, 3, 2.6, 7, created)), "in nobody's events_out"},
		{"a watch got the delete", 6, Break, add(answer(2, 3, 2.6, 7, gone)), "in nobody's events_out"},
		{"another watch of the stream got the delete", 6, Break,
			add(watchID(answer(1, 4, 2.6, 7, gone), 1)), "in nobody's events_out"},
		{"the create was never hidden", 6, Break, both(replace(1, 2, answer(1, 2, 2.2, 4)),
			replace(2, 2, marked(answer(2, 2, 2.5, 7, gone, kept), record.DidHid, kept))), hid},
		{"the delete was never hidden", 6, Break, both(drop(1, 3),
			replace(2, 2, marked(answer(2, 2, 2.5, 7, created, kept), record.DidHid, kept))), hid},
		{"another change hidden", 6, Break, both(add(closedAt(2, 2.6)),
			change(2, 2, func(m *record.Message) { unsent(m); m.EventsOut, m.Did = nil, record.DidHid })),
			"hides only the two changes"},
		{"a later change of the key hidden", 6, Break,
			add(hidden(answer(1, 4, 2.6, 8, change2(record.EventPut, ghost, 8, 8)))), "hides only the two changes"},
		{"another key hidden at the revision of the create", 6, Break,
			add(hidden(answer(1, 4, 2.6, 8, change2(record.EventPut, keep, 4, 2)))), "hides only the two changes"},
		{"the delete of minus was never answered", 6, Break, neverAnswered(4, 3), "before the client was told"},
		{"a watch response held", 6, Break, add(held(answer(1, 4, 2.6, 7, kept), 4.7)), "only hides changes"},
	})
}

func TestLostTwinAndClean(t *testing.T) {
	response := record.DirResponse
	sent, create := "a watch was sent the create", "the call of a create"
	refusesRows(t, []planted{
		{"no watch got the create", 6, Twin, both(drop(1, 2), drop(2, 2)), sent},
		{"the watches got another change", 6, Twin,
			both(replace(1, 2, answer(1, 2, 2.2, 4, kept)), drop(2, 2)), sent},
		{"the create never left for a watch", 6, Twin, both(change(1, 2, unsent), change(2, 2, unsent),
			add(closedAt(1, 2.3), closedAt(2, 2.3))), sent},
		{"the watches got a later change of the key", 6, Twin,
			both(replace(1, 2, answer(1, 2, 2.2, 5, updated)), drop(2, 2)), sent},
		{"the watches got another key at that revision", 6, Twin, both(replace(1, 2,
			answer(1, 2, 2.2, 4, change2(record.EventPut, keep, 4, 2))), drop(2, 2)), sent},
		{"held 1.9 seconds", 6, Twin, when(3, response, 2.1, 4), "is held for"},
		{"the held confirmation says refused", 6, Twin, told(3, refused(4)), create},
		{"the held answer is of an update", 6, Twin, asks(3, func(r *record.CallRequest) { r.Condition.N = 3 }), create},
		{"the watches got a delete at that revision", 6, Twin, both(replace(1, 2,
			answer(1, 2, 2.2, 4, change2(record.EventDelete, ghost, 4, 0))), drop(2, 2)), sent},
		{"no create", 6, Clean, without1(3), create},
		{"the create refused", 6, Clean, told(3, refused(4)), create},
		{"the create of another key", 6, Clean, asks(3, onKey(keep)), create},
		{"an update, not a create", 6, Clean, asks(3, func(r *record.CallRequest) { r.Condition.N = 3 }), create},
	})
	accepts(t, []planted{
		{"held 2 seconds to the microsecond", 6, Twin, when(3, response, 2.25, 4.25), ""},
		{"the delete answered as the confirmation left", 6, Break, when(4, response, 2.25, 2.4), ""},
	})
}
