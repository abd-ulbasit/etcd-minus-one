package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The rules of the variant hold for the target after the marker as they did before.
func TestTheRulesOfTheVariantStillHold(t *testing.T) {
	keepToo := change2(record.EventPut, keep, 14, 2)
	refusesAfter(t, []planted{
		{"nothing was hidden", 1, Break, onBoth(5, let), "the change was hidden"},
		{"one watch got it", 1, Break, change(2, 5, let), "in nobody's events_out"},
		{"held 1.9 seconds", 1, Twin, onBoth(5, func(m *record.Message) { m.TOut = at(6.9) }),
			"got it, held"},
		{"never sent on", 1, Clean, both(both(onBoth(5, unsent), onBoth(6, unsent)),
			both(onBoth(7, unsent), add(closedAt(1, 7), closedAt(2, 7)))),
			"minus never sent it on"},
		{"it hid another key too", 1, Break, change(1, 5, func(m *record.Message) {
			m.EventsIn = record.Events{updateOfPod(11), keepToo}
			m.EventsOut = nil
			m.TOut, m.HashOut = 0, ""
		}), "the flag hides only the change"},
	})
	// What etcd put into the held message beside the target only waits with it.
	acceptsAfter(t, []planted{{"the next update is in the held message", 1, Twin,
		onBoth(5, func(m *record.Message) {
			m.EventsIn = record.Events{updateOfPod(11), updateOfPod(12)}
			m.EventsOut = m.EventsIn
		}), ""}})
}

func TestEveryOtherChangePassed(t *testing.T) {
	atOnce, sent := "passed at once, or waited behind", "was sent on: no watch was sent revision"
	call := "every other call of the key passed at once"
	slow := func(pos int, from, to float64) edit {
		return onBoth(pos, func(m *record.Message) { m.TIn, m.TOut = at(from), at(to) })
	}
	gone := onBoth(7, unsent)
	end := add(closedAt(1, 7), closedAt(2, 7))
	refusesAfter(t, []planted{
		{"an update from before the marker was late", 1, Break, slow(4, 2.2, 4.2), atOnce},
		{"a later update was late", 1, Break, slow(7, 6, 8), atOnce},
		{"a later update was late in a clean run", 1, Clean, slow(7, 6, 8), atOnce},
		// The held one came at 5 and left at 7.001.
		{"it waited longer than the held one", 1, Twin, both(slow(6, 5.0001, 7.2), slow(7, 6, 7.2)), atOnce},
		{"it came after the held one had left", 1, Twin, slow(7, 7.001, 9.001), atOnce},
		// Only a held message makes others wait: this one has no change of the key and is just slow.
		{"it waited behind a slow message", 1, Clean, both(
			change(1, 6, func(m *record.Message) {
				m.EventsIn = record.Events{change2(record.EventPut, keep, 12, 2)}
				m.EventsOut, m.TOut = m.EventsIn, at(8)
			}), change(1, 7, func(m *record.Message) { m.TOut = at(8) })), atOnce},
		{"an update was never sent on", 1, Break, both(gone, end), sent},
		{"an update was never sent on", 1, Clean, both(gone, end), sent},
		{"a watch change of the object was late", 5, Break, change(1, 3,
			func(m *record.Message) { m.TOut = at(10.2) }), atOnce},
		{"another request was late", 5, Break, when(10, record.DirRequest, 8, 10), call},
		{"another answer was late", 5, Twin, when(10, record.DirResponse, 8.1, 10.1), call},
		{"another call of a clean run was late", 5, Clean, when(9, record.DirRequest, 5.5, 7.5), call},
	})
	acceptsAfter(t, []planted{
		{"one watch did not get it, the other did", 1, Clean, both(change(1, 7, unsent), end), ""},
		{"just under the delay", 1, Break, slow(7, 6, 7.999999), ""},
		{"behind the held one and as long as it", 1, Twin, both(slow(6, 5.0001, 7.0011), slow(7, 6, 7.0011)), ""},
		{"a late call of another key", 5, Break,
			both(add(rpc(20, txn, 9, put(keep, 2), said(30))...), when(20, record.DirRequest, 9, 11.5)), ""},
		{"a read of the object before the target", 5, Break,
			add(rpc(20, get, 4, read(web), shows(10, 6))...), ""},
	})
}
