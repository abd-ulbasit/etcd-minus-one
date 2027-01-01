package fired

import (
	"strings"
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

// The number in the message is the wait.
func TestTheWaitIsNamed(t *testing.T) {
	late := onBoth(7, func(m *record.Message) { m.TOut = at(8) })
	slow := when(10, record.DirRequest, 8, 10)
	for _, c := range []struct {
		name    string
		log     record.Log
		edit    edit
		row     int
		variant Variant
		waited  string
	}{
		{"a change", skipBreak(), late, 1, Break, "waited 2000000 us"},
		{"a call", dropBreak(), slow, 5, Break, "waited 2000000 us"},
	} {
		c.edit(&c.log)
		_, err := CheckCluster(c.log, clusterRow(c.row), c.variant)
		if err == nil || !strings.Contains(err.Error(), c.waited) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.waited)
		}
	}
}

// Two updates after the marker are enough in a clean run of row 5.
func TestTwoUpdatesAfterTheMarkerAreEnough(t *testing.T) {
	acceptsAfter(t, []planted{{"two updates", 5, Clean, both(without1(10), without1(11)), ""}})
}

// web-0 is deleted and made again before it is updated. The target is the first update.
func TestTheTargetIsTheFirstOfItsType(t *testing.T) {
	gone := change2(record.EventDelete, web0, 11, 0)
	again := change2(record.EventPut, web0, 12, 12)
	update := change2(record.EventPut, web0, 13, 12)
	l := logAfter(1, Break, joined(podWatches(), each(func(s int) []record.LogLine {
		return []record.LogLine{answer(s, 5, 5, 11, gone), answer(s, 6, 5.5, 12, again),
			hidden(answer(s, 7, 6, 13, update)), answer(s, 8, 6.5, 14, change2(record.EventPut, web0, 14, 12))}
	}))...)
	mustBeWritable(t, "made again", l)
	report, err := CheckCluster(l, clusterRow(1), Break)
	if err != nil || report.Revision != 13 {
		t.Errorf("want the update at 13: %+v, %v", report, err)
	}
}

// A create of the object after the marker is no update of it, also when etcd refused it.
func TestACreateIsNoUpdate(t *testing.T) {
	create := add(rpc(20, txn, 4, put(web, 0), refused(10))...)
	acceptsAfter(t, []planted{
		{"a create before the target", 5, Break, create, ""},
		{"a create before the target", 5, Twin, create, ""},
		{"a create before the target", 5, Clean, create, ""},
	})
}

// minus hides the target out of a response that also has the next change: that one still goes out.
func TestOnlyWhatWasCutWasHidden(t *testing.T) {
	both := onBoth(5, func(m *record.Message) {
		m.EventsIn = record.Events{updateOfPod(11), updateOfPod(12)}
		m.TOut = m.TIn + 10
		*m = hidden(*m)
	})
	acceptsAfter(t, []planted{{"the target and the next in one message", 1, Break, both, ""}})
}

// A held message makes only what is behind it on its own stream wait.
func TestAHeldMessageOfAnotherStreamIsNoExcuse(t *testing.T) {
	third := add(open(4, methodWatch), plain(4, record.DirRequest, 1, 1), answer(4, 1, 1.1, 3),
		sentAt(answer(4, 2, 5.5, 12, updateOfPod(12)), 7.6))
	refusesAfter(t, []planted{{"a slow watch beside the held ones", 1, Twin, third,
		"passed at once, or waited behind"}})
}

func TestALateReadOfTheObjectIsSeen(t *testing.T) {
	read := add(rpc(20, get, 4, read(web), shows(10, 6))...)
	refusesAfter(t, []planted{{"a late read", 5, Break, both(read, when(20, record.DirRequest, 4, 6)),
		"every other call of the key passed at once"}})
}

// With two creates of the marker it does not matter which is the newer one.
func TestAnOlderSecondCreateCounts(t *testing.T) {
	once := "the key of -after was created exactly once"
	refusesAfter(t, []planted{{"the marker twice, the second older", 1, Break, create(said(8)), once}})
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
		// The held one came at 5 and left at 7.001. The delay of the row is 2 seconds.
		{"it left the delay or more after the held one", 1, Twin, both(slow(6, 7, 9.001), slow(7, 7, 9.001)), atOnce},
		{"it came as the held one left", 1, Twin, slow(7, 7.001, 9.001), atOnce},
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
		{"behind the held one and just under the delay after it", 1, Twin,
			both(slow(6, 7, 9.000999), slow(7, 7, 9.000999)), ""},
		// The key is written again right behind the target. It is sent just after the held one, so
		// it has waited longer than that one did.
		{"in with the held one, out 100 us after it", 1, Twin, both(slow(6, 5, 7.0011), slow(7, 6, 7.0011)), ""},
		{"in 50 us after it, out 100 us after it", 1, Twin,
			both(slow(6, 5.00005, 7.0011), slow(7, 6, 7.0011)), ""},
		{"a late call of another key", 5, Break,
			both(add(rpc(20, txn, 9, put(keep, 2), said(30))...), when(20, record.DirRequest, 9, 11.5)), ""},
		{"a read of the object before the target", 5, Break,
			add(rpc(20, get, 4, read(web), shows(10, 6))...), ""},
	})
}
