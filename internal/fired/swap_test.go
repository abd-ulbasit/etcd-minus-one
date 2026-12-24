package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestSwapBreakRules(t *testing.T) {
	swapped, both2 := record.DidSwapped, "got them swapped"
	// inOrder is watch 2 as it would be with no flag at all.
	inOrder := replace(2, 3, answer(2, 3, 5.3, 6, updated, between, deleted))
	noBoth := both(drop(2, 3), add(closedAt(1, 6)), change(1, 3, unsent), change(1, 5, unsent))
	refusesRows(t, []planted{
		{"one of two watches got the old order", 2, Break, inOrder, both2},
		{"marked but left in order", 2, Break, both(arrives(1, 3, 5, 5.2), arrives(1, 4, 5.2, 5.21)), both2},
		{"one message marked and not exchanged", 2, Break, both(out(2, 3, updated, between, deleted),
			change(2, 3, func(m *record.Message) { m.HashOut = "aa" })), both2},
		{"the old order first and then the other", 2, Break,
			add(answer(2, 4, 8, 7, updated)), both2},
		{"the second change is of another key", 2, Break, both(
			replace(1, 4, marked(sentAt(answer(1, 4, 5.2, 6, notOurs), 5.21), swapped)),
			replace(2, 3, answer(2, 3, 5.3, 6, updated))), "the next change of the key was seen"},
		{"no watch was sent both", 2, Break, noBoth, "a watch was sent both changes"},
		{"another message swapped", 2, Break, did(1, 5, swapped), "only the change and the next one"},
		{"the change itself overtaken by an unmarked one", 2, Break, did(1, 4, ""), "order on a stream"},
		{"passed what was ahead of the change", 2, Break,
			both(arrives(1, 2, 4.9, 5.215), arrives(1, 3, 5, 5.22)), "order on a stream"},
		{"a third message passed", 2, Break, arrives(1, 5, 5.205, 5.205), "order on a stream"},
		{"the message between moved", 2, Break, out(2, 3, deleted, updated, between), "nothing else does"},
		{"sent with no events", 2, Break, out(2, 3), "nothing else does"},
		{"one of the two, and altered", 2, Break, out(1, 3, between), "nothing else does"},
		{"etcd sent them the other way round", 2, Break,
			replace(2, 3, marked(answer(2, 3, 5.3, 6, deleted, between, updated), swapped,
				updated, between, deleted)), both2},
		{"marked on a stream without the change", 2, Break, both(drop(2, 3), drop(2, 2),
			arrives(2, 1, 1.1, 3), add(marked(sentAt(answer(2, 2, 1.2, 6, deleted), 1.3), swapped))),
			"order on a stream"},
		{"exchanged, bytes unchanged", 2, Break,
			change(2, 3, func(m *record.Message) { m.HashOut = m.HashIn }), "changes the bytes"},
		{"bytes changed, events not", 2, Break,
			change(1, 3, func(m *record.Message) { m.HashOut = "bb" }), "hash_in equals hash_out"},
		{"held ahead of the change", 2, Break, did(1, 2, record.DidHeld), "what is behind it are held"},
		{"held another row's way", 2, Break, did(1, 5, record.DidOvertook), "another row's flag"},
	})
}

func TestSwapBreakThatPasses(t *testing.T) {
	accepts(t, []planted{
		{"the held one is marked held", 2, Break, did(1, 3, record.DidHeld), ""},
		{"both left in the same microsecond", 2, Break,
			both(arrives(1, 3, 5, 5.21), arrives(1, 4, 5.2, 5.21)), ""},
		{"a message was never sent on the only stream", 2, Break, both(drop(2, 3),
			change(1, 5, unsent), add(closedAt(1, 6.5))), ""},
		{"what is behind is marked held", 2, Break, did(1, 5, record.DidHeld), ""},
		{"the stream closed between the two", 2, Break, both(change(1, 3, unsent),
			change(1, 5, unsent), add(closedAt(1, 6))), ""},
		{"an unsent message kept its mark", 2, Break, both(add(closedAt(2, 6)), change(2, 3, unsent),
			out(2, 3)), ""},
	})
}

func TestSwapTwinRules(t *testing.T) {
	waited := "waited behind the held one"
	refusesRows(t, []planted{
		{"the second change came after the release", 2, Twin, arrives(1, 4, 7.5, 7.5), waited},
		{"the second change came as the held one left", 2, Twin, arrives(1, 4, 7.001, 7.001), waited},
		{"no second change", 2, Twin, drop(1, 4), waited},
		{"the second change is of another key", 2, Twin, replace(1, 4,
			sentAt(answer(1, 4, 5.2, 6, notOurs), 7.001)), waited},
		{"the second change is for another watch", 2, Twin,
			change(1, 4, func(m *record.Message) { m.Watch = 1 }), waited},
		{"a later change than the next one", 2, Twin, both(add(sentAt(answer(2, 4, 8, 9,
			change2(record.EventPut, ghost, 8, 8)), 8)), replace(1, 4,
			sentAt(answer(1, 4, 5.2, 9, change2(record.EventDelete, ghost, 9, 0)), 7.001))), waited},
		{"the second change was never sent", 2, Twin,
			both(change(1, 4, unsent), add(closedAt(1, 7.5))), waited},
		{"held for 1.9 seconds", 2, Twin, both(arrives(1, 3, 5, 6.9), arrives(1, 4, 5.2, 6.9)), "the first watch"},
		{"held for 3.1 seconds", 2, Twin, both(arrives(1, 3, 5, 8.1), arrives(1, 4, 5.2, 8.1)),
			"sent less than 3s"},
		{"a swap in a twin", 2, Twin, did(1, 4, record.DidSwapped), "nothing is hidden"},
		{"overtaking in a twin", 2, Twin, both(did(1, 4, record.DidSwapped), arrives(1, 4, 5.2, 6)),
			"order on a stream"},
	})
}
