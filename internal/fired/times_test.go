package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// sent makes one response leave at second t.
func sent(stream, pos int, t float64) edit {
	return change(stream, pos, func(m *record.Message) { m.TOut = at(t) })
}

// openedAt moves the time on the open line of a stream. The line stays where it is.
func openedAt(stream int, t float64) edit {
	return func(l *record.Log) {
		for i, line := range l.Lines {
			if o, ok := line.(record.Open); ok && o.Stream == stream {
				o.T = at(t)
				l.Lines[i] = o
			}
		}
	}
}

// Every stream closes in the end, so a close line alone must not excuse a message that
// minus kept back.
func TestAStreamThatClosedLaterExcusesNothing(t *testing.T) {
	rule := "hidden, or its stream closed"
	swallowed := change(2, 2, unsent)
	noMark := change(2, 2, func(m *record.Message) { m.Did = "" })
	refuses(t, []broken{
		{"held delete swallowed", Twin, both(swallowed, add(closedAt(2, 500))), rule},
		{"unmarked delete swallowed", Twin, both(swallowed, noMark, add(closedAt(2, 500))), rule},
		{"later update swallowed", Twin, both(change(1, 4, unsent), add(closedAt(1, 500))), rule},
		{"update swallowed", Clean, add(answer(1, 4, 6, 6, keepPut), closedAt(1, 500),
			unsentAnswer(1, 5, 6)), rule},
		{"request swallowed", Clean, add(func() record.Message {
			m := plain(2, record.DirRequest, 2, 6)
			unsent(&m)
			return m
		}(), closedAt(2, 500)), rule},
		{"3 seconds before the close", Clean, add(unsentAnswer(2, 2, 6), closedAt(2, 9)), rule},
	})
}

// unsentAnswer is an empty watch response that never left.
func unsentAnswer(stream, pos int, t float64) record.Message {
	m := answer(stream, pos, t, 6)
	unsent(&m)
	return m
}

// In a twin the change is due 2 seconds after first sight, at second 7. A watch that saw it
// before then may only miss it if its stream closed before then.
func TestTwinUnsentChange(t *testing.T) {
	onTime := "on time"
	held := func(m *record.Message) { unsent(m); m.Did = record.DidHeld }
	refuses(t, []broken{
		{"closed when it was due", Twin, both(change(2, 2, unsent), add(closedAt(2, 7))), onTime},
		{"closed after it was due", Twin, both(change(2, 2, unsent), add(closedAt(2, 8))), onTime},
		{"held after the delay, never sent", Twin, both(change(3, 1, held), add(closedAt(3, 101))), onTime},
		{"early after one that closed", Twin, both(change(2, 2, unsent), add(closedAt(2, 6.5),
			open(4, methodWatch), sentAt(answer(4, 1, 6.5, 5, ghostDelete), 6.6))), "no watch got it earlier"},
	})
	l := goodTwin()
	both(change(2, 2, unsent), add(closedAt(2, 6.999)))(&l)
	if _, err := Check(l, wants[Twin]); err != nil {
		t.Errorf("closed before the change was due: %v", err)
	}
}

// The delay may be exactly late_us.
func TestTwinSentExactlyWhenDue(t *testing.T) {
	l := goodTwin()
	both(sent(1, 3, 7), sent(1, 4, 7), sent(2, 2, 7))(&l)
	if _, err := Check(l, wants[Twin]); err != nil {
		t.Error(err)
	}
}

// First sight is the earliest arrival on any stream, not that of the lowest stream number.
func TestFirstSightOnAnyStream(t *testing.T) {
	earlier := change(2, 2, func(m *record.Message) { m.TIn = at(4.9) })
	l := goodTwin()
	// Sent 1.95 s after stream 1 saw it, and 2.05 s after stream 2 did.
	both(earlier, sent(1, 3, 6.95), sent(1, 4, 6.95), sent(2, 2, 6.95))(&l)
	report, err := Check(l, wants[Twin])
	if err != nil || report.FirstSeen != at(4.9) || len(report.Got) != 3 || report.Got[0].Stream != 2 {
		t.Errorf("%v: %+v", err, report)
	}
	refuses(t, []broken{{"3 seconds after the true first sight", Twin,
		both(earlier, sent(1, 3, 7.95), sent(1, 4, 7.95)), "on time"}})
}

func TestMessagesLieInTheTimeOfTheirStream(t *testing.T) {
	rule := "while its stream is open"
	refuses(t, []broken{
		{"arrives before the open", Clean, openedAt(1, 50), rule},
		{"leaves after the close", Clean, add(closedAt(1, 5)), rule},
		{"arrives after the close", Clean, add(unsentAnswer(2, 2, 5), closedAt(2, 4)), rule},
	})
}
