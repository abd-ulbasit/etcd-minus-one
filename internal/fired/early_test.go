package fired

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestEarlyBreakRules(t *testing.T) {
	left := "while the change was held"
	overtook := record.DidOvertook
	passed := marked(sentAt(answer(1, 4, 3, 6, notOurs), 3), overtook)
	refusesRows(t, []planted{
		{"progress below the held revision", 4, Break,
			change(1, 3, func(m *record.Message) { m.Revision = 3 }), left},
		{"progress after the release", 4, Break,
			both(replace(1, 3, marked(sentAt(answer(1, 3, 4.5, 4), 4.5), overtook)),
				arrives(1, 4, 4.6, 4.6)), left},
		{"progress left after the change", 4, Break,
			both(arrives(1, 3, 2.5, 4.1), arrives(1, 4, 3, 4.2)), left},
		{"progress ahead of the change", 4, Break, both(replace(1, 3, sentAt(answer(1, 3, 2.5, 3), 4)),
			change(1, 1, func(m *record.Message) { m.Did, m.Revision = overtook, 4 })), left},
		{"progress of another watch", 4, Break, both(change(1, 3, func(m *record.Message) { m.Watch = 1 }),
			change(1, 4, func(m *record.Message) { m.Watch = 1 })), left},
		{"progress never sent", 4, Break,
			both(add(closedAt(1, 4)), change(1, 3, unsent), change(1, 4, unsent)), left},
		{"progress that overtook was altered", 4, Break,
			change(1, 3, func(m *record.Message) { m.HashOut = "bb" }), "hash_in equals hash_out"},
		{"progress not marked", 4, Break, both(did(1, 3, ""), arrives(1, 3, 2.5, 4)), left},
		{"the change not marked held", 4, Break, did(1, 2, ""), left},
		{"the change never left", 4, Break,
			both(add(closedAt(1, 4.5)), change(1, 2, unsent), change(1, 4, unsent)), left},
		{"a change of another key passed", 4, Break, replace(1, 4, passed), "without events overtakes"},
		{"the other change left early, unmarked", 4, Break, arrives(1, 4, 3, 3), "order on a stream"},
		{"held ahead of the change", 4, Break, did(2, 1, record.DidHeld), "what is behind it are held"},
		{"hidden as well", 4, Break, did(1, 4, record.DidHid), "another row's flag"},
		{"the only progress may answer a cancel", 4, Break, drop(1, 4), left},
		{"another stream got the change at once", 4, Break,
			replace(2, 2, answer(2, 2, 2, 4, created)), "no watch got it earlier"},
		{"another stream got it held, but not for long", 4, Break,
			arrives(2, 2, 2, 2.1), "no watch got it earlier"},
		{"held for 1.9 seconds", 4, Break, arrives(1, 2, 2, 3.9), "the first watch"},
		{"answered for etcd", 4, Break, add(record.Close{Stream: 1, Status: "OK", T: at(5),
			Ending: &record.Ending{TIn: at(5), StatusIn: "OK", Did: record.DidAnswered}}), "of its own"},
		{"a call of its own", 4, Break, add(record.Open{Stream: 3, Method: methodWatch, T: at(5), For: 1}),
			"of its own"},
	})
}

func TestEarlyBreakThatPasses(t *testing.T) {
	accepts(t, []planted{
		{"progress for all watches", 4, Break, change(1, 3, func(m *record.Message) { m.Watch = -1 }), ""},
		{"a watch that came back after the release", 4, Break, add(open(3, methodWatch),
			plain(3, record.DirRequest, 1, 4.5), answer(3, 1, 5, 7, created)), ""},
		{"progress left in the microsecond of the change", 4, Break, arrives(1, 3, 2.5, 4), ""},
		{"the stream closed as etcd ended it", 4, Break, add(record.Close{Stream: 1, Status: "OK", T: at(5),
			Ending: &record.Ending{TIn: at(5), StatusIn: "OK"}}), ""},
	})
}

func TestEarlyTwinRules(t *testing.T) {
	waited := "waited behind the held one"
	refusesRows(t, []planted{
		{"the only progress came after the release", 4, Twin,
			both(arrives(1, 3, 4.5, 4.5), arrives(1, 4, 4.6, 4.6)), waited},
		{"the only progress may answer a cancel", 4, Twin, drop(1, 4), waited},
		{"progress below the revision", 4, Twin,
			change(1, 3, func(m *record.Message) { m.Revision = 3 }), waited},
		{"progress of another watch", 4, Twin, both(change(1, 3, func(m *record.Message) { m.Watch = 1 }),
			change(1, 4, func(m *record.Message) { m.Watch = 1 })), waited},
		{"a change, not progress", 4, Twin,
			replace(1, 3, sentAt(answer(1, 3, 2.5, 7, kept), 4.002)), waited},
		{"progress that overtook", 4, Twin, both(did(1, 3, record.DidOvertook), arrives(1, 3, 2.5, 2.6)),
			"order on a stream"},
		{"marked overtook", 4, Twin, did(1, 3, record.DidOvertook), "nothing is hidden"},
		{"held for 1.9 seconds", 4, Twin, arrives(1, 2, 2, 3.9), "the first watch"},
		{"held for 3.1 seconds", 4, Twin, both(arrives(1, 2, 2, 5.1), arrives(1, 3, 2.5, 5.1)),
			"sent less than 3s"},
	})
}

func TestProgressForAllWatchesCountsInATwin(t *testing.T) {
	accepts(t, []planted{
		{"watch -1", 4, Twin, change(1, 3, func(m *record.Message) { m.Watch = -1 }), ""},
	})
}

// Two watches of one stream: the first got the create at once, the second is the one that
// was held and overtaken.
func TestEarlyBreakHoldsEveryWatch(t *testing.T) {
	l := logOfRow(4, Break,
		answer(1, 2, 2, 4, created),
		watchID(held(answer(1, 3, 2, 4, created), 4), 1),
		watchID(marked(sentAt(answer(1, 4, 2.5, 4), 2.51), record.DidOvertook), 1),
		watchID(sentAt(answer(1, 5, 3, 7, kept), 4), 1),
	)
	write(t, l)
	_, err := CheckRow(l, row(4), Break)
	if err == nil || !strings.Contains(err.Error(), "the first watch") {
		t.Errorf("want refusal, got %v", err)
	}
}
