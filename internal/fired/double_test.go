package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestDoubleBreakRules(t *testing.T) {
	twice := "got it twice"
	other := change2(record.EventPut, ghost, 9, 4)
	older := change2(record.EventPut, keep, 3, 2)
	refusesRows(t, []planted{
		{"once on one of two watches", 3, Break,
			replace(2, 2, answer(2, 2, 2.1, 5, created, between)), twice},
		{"three times", 3, Break, out(1, 2, created, created, created), twice},
		{"two doubled messages for one watch", 3, Break,
			add(marked(answer(1, 4, 6, 7, created), record.DidDoubled, created, created)), twice},
		{"the second copy has another revision", 3, Break, out(1, 2, created, other),
			"copies of the change"},
		{"another event doubled", 3, Break, out(2, 2, created, between, between),
			"copies of the change"},
		{"an event lost", 3, Break, out(2, 2, created, created), "copies of the change"},
		{"sent with no events", 3, Break, out(2, 2), "copies of the change"},
		{"marked, nothing added", 3, Break, out(1, 2, created), "copies of the change"},
		{"a message without the change doubled", 3, Break,
			replace(1, 3, marked(answer(1, 3, 3, 7, kept), record.DidDoubled, kept, kept)),
			"only the change is doubled"},
		{"doubled, bytes unchanged", 3, Break,
			change(1, 2, func(m *record.Message) { m.HashOut = m.HashIn }), "changes the bytes"},
		{"no watch was sent it", 3, Break, both(add(closedAt(1, 3), closedAt(2, 3)),
			change(1, 2, unsent), change(1, 3, unsent), change(2, 2, unsent)), "a watch was sent the change"},
		{"held as well", 3, Break, did(1, 3, record.DidHeld), "nothing is held"},
		{"a swap as well", 3, Break, did(1, 3, record.DidSwapped), "another row's flag"},
		{"arrived before the one ahead", 3, Break, arrives(1, 3, 1.5, 1.5), "times never go back"},
		{"the copy is at the end of its message", 3, Break, out(2, 2, created, between, created),
			"copies of the change"},
		{"the copy is ahead of an older event", 3, Break, replace(2, 2,
			marked(answer(2, 2, 2.1, 4, older, created), record.DidDoubled, created, older, created)),
			"copies of the change"},
		{"a doubled message overtook", 3, Break, both(arrives(1, 2, 2, 3), replace(1, 3, watchID(
			marked(sentAt(answer(1, 3, 2.1, 4, created), 2.2), record.DidDoubled, created, created), 1))),
			"order on a stream"},
	})
}

func TestDoubleBreakThatPasses(t *testing.T) {
	accepts(t, []planted{
		{"two watches of one stream", 3, Break, both(drop(2, 2), replace(1, 3, watchID(
			marked(answer(1, 3, 2.1, 4, created), record.DidDoubled, created, created), 1))), ""},
		{"an unsent doubled message", 3, Break,
			both(add(closedAt(2, 3)), change(2, 2, unsent), out(2, 2)), ""},
	})
}

func TestDoubleTwinRules(t *testing.T) {
	refusesRows(t, []planted{
		{"doubled in the twin", 3, Twin, did(1, 2, record.DidDoubled), "nothing is hidden"},
		{"held for 1.9 seconds", 3, Twin, arrives(1, 2, 2, 3.9), "the first watch"},
		{"held for 3.1 seconds", 3, Twin, arrives(1, 2, 2, 5.1), "sent less than 3s"},
		{"one watch got it early", 3, Twin, arrives(2, 2, 2.1, 3), "no watch got it earlier"},
	})
}
