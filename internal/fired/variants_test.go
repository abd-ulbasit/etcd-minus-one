package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// noTarget renames the deleted key everywhere, as if the flag had a typo or nothing was deleted.
func noTarget(l *record.Log) {
	for _, m := range l.Messages() {
		if m.WatchResponse == nil {
			continue
		}
		for _, events := range []record.Events{m.EventsIn, m.EventsOut} {
			for i := range events {
				if events[i] == ghostDelete {
					events[i].Key += "-typo"
				}
			}
		}
	}
}

// leak passes the change on to a watch that comes back.
func leak(revision int64) edit {
	e := ghostDelete
	e.Revision = revision
	return add(open(3, methodWatch), answer(3, 1, 9, 6, e))
}

// afterTheHiding leaves stream 1 with the one given response after the hidden one,
// and takes away the other watch that lost the change.
func afterTheHiding(next record.Message, more ...record.LogLine) edit {
	return both(replace(1, 4, next), add(more...), without(func(line record.LogLine) bool {
		m, ok := line.(record.Message)
		return ok && m.Stream == 2 && m.Pos == 2
	}))
}

func watchID(m record.Message, id int64) record.Message {
	m.Watch = id
	return m
}

func TestBreakRules(t *testing.T) {
	later := "a later message"
	refuses(t, []broken{
		{"target never seen", Break, noTarget, "the target was seen"},
		{"two revisions of the target", Break, leak(7), "one revision"},
		{"nothing hidden", Break, both(replace(1, 3, answer(1, 3, 5, 5, ghostDelete)),
			replace(2, 2, answer(2, 2, 5.2, 6, ghostDelete, keepPut))), "the change was hidden"},
		{"another change hidden too", Break, replace(1, 2, hidden(answer(1, 2, 2, 4, ghostPut))), "only the change"},
		{"marked held", Break, change(1, 4, func(m *record.Message) { m.Did = record.DidHeld }), "nothing is held"},
		{"a watch got it", Break, leak(5), "in nobody's events_out"},
		{"nothing later", Break, afterTheHiding(answer(1, 4, 5.1, 4)), later},
		{"newer event for another watch", Break, afterTheHiding(watchID(answer(1, 4, 5.1, 6, keepPut), 1)), later},
		{"only an older event follows", Break, afterTheHiding(answer(1, 4, 5.1, 6, ghostPut)), later},
		{"progress below the revision", Break, afterTheHiding(answer(1, 4, 5.1, 4), answer(1, 5, 6, 4)), later},
		{"last empty answer may be a cancel", Break, afterTheHiding(answer(1, 4, 5.1, 6)), later},
		{"newer only before the loss", Break,
			both(afterTheHiding(answer(1, 4, 5.1, 4)), change(1, 1, func(m *record.Message) { m.Revision = 9 })), later},
		{"progress of another watch", Break,
			afterTheHiding(watchID(answer(1, 4, 5.1, 5), 1), answer(1, 5, 6, 4)), later},
		{"only another watch is answered after it", Break,
			afterTheHiding(answer(1, 4, 5.1, 5), watchID(answer(1, 5, 6, 5), 1)), later},
		{"newer event never sent", Break,
			both(afterTheHiding(answer(1, 4, 5.1, 6, keepPut), closedAt(1, 6)), change(1, 4, unsent)), later},
	})
}

// Progress counts as a later message: for all watches of a stream (watch -1), or for the
// watch itself when more follows.
func TestProgressIsALaterMessage(t *testing.T) {
	for name, e := range map[string]edit{
		"for all watches":   afterTheHiding(watchID(answer(1, 4, 5.1, 5), -1)),
		"for the one watch": afterTheHiding(answer(1, 4, 5.1, 5), answer(1, 5, 6, 5)),
		"only the cut message itself": without(func(line record.LogLine) bool {
			m, ok := line.(record.Message)
			return ok && m.Stream == 1 && m.Pos == 4
		}),
	} {
		l := goodBreak()
		e(&l)
		if _, err := Check(l, wants[Break]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTwinRules(t *testing.T) {
	first := "the first watch"
	refuses(t, []broken{
		{"target never seen", Twin, noTarget, "the target was seen"},
		{"something hidden", Twin, replace(1, 2, hidden(answer(1, 2, 2, 4, ghostPut))), "nothing is hidden"},
		{"not marked", Twin, change(1, 3, func(m *record.Message) { m.Did = "" }), first},
		{"too early", Twin, both(sent(1, 3, 6.999), sent(2, 2, 7.001)), first},
		{"at 3 seconds", Twin, both(sent(1, 3, 8), sent(1, 4, 8)), first},
		{"never sent", Twin, both(add(closedAt(1, 6)), change(1, 3, unsent), change(1, 4, unsent)), first},
		{"another watch got it early", Twin, sent(2, 2, 6.5), "no watch got it earlier"},
		{"another watch waited too long", Twin, sent(2, 2, 8), "on time"},
		{"held something else", Twin, change(1, 4, func(m *record.Message) { m.Did = record.DidHeld }), "only the change is held"},
	})
}

func TestCleanRules(t *testing.T) {
	refuses(t, []broken{
		{"delete never seen", Clean, noTarget, "the target was seen"},
		{"delete never sent", Clean, both(add(closedAt(1, 6)), change(1, 3, unsent)), "got the change"},
		{"flag did something", Clean, change(1, 3, func(m *record.Message) { m.Did = record.DidHeld }), "did is empty"},
	})
}
