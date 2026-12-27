package fired

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func isOpen(stream int) func(record.LogLine) bool {
	return func(line record.LogLine) bool {
		o, ok := line.(record.Open)
		return ok && o.Stream == stream
	}
}

func isClose(stream int) func(record.LogLine) bool {
	return func(line record.LogLine) bool {
		c, ok := line.(record.Close)
		return ok && c.Stream == stream
	}
}

// openLast moves the open line of a stream behind its messages.
func openLast(l *record.Log) {
	without(isOpen(1))(l)
	add(open(1, methodWatch))(l)
}

// closedAt is the close line of a stream that ended at second t.
func closedAt(stream int, t float64) record.Close {
	return record.Close{Stream: stream, Status: "Canceled", T: at(t),
		Ending: &record.Ending{TIn: at(t), StatusIn: "Canceled"}}
}

func TestSettingMustFitTheVariant(t *testing.T) {
	set := func(f func(*record.Setting)) edit { return func(l *record.Log) { f(l.Run.Setting) } }
	refuses(t, []broken{
		{"no setting", Clean, func(l *record.Log) { l.Run.Setting = nil }, "flag, target and delay"},
		{"break without flag", Break, set(func(s *record.Setting) { s.Flag = "" }), "flag, target and delay"},
		{"break of another key", Break, set(func(s *record.Setting) { s.Target = "DELETE:" + keep }), "flag, target and delay"},
		{"break with delay", Break, set(func(s *record.Setting) { s.LateUS = 2_000_000 }), "flag, target and delay"},
		{"twin with 1 second", Twin, set(func(s *record.Setting) { s.LateUS = 1_000_000 }), "flag, target and delay"},
		{"clean with flag", Clean, set(func(s *record.Setting) { s.Flag = record.FlagSkipChange }), "flag, target and delay"},
		{"clean with target", Clean, set(func(s *record.Setting) { s.Target = target }), "flag, target and delay"},
	})
}

func TestStreamsAndPositions(t *testing.T) {
	refuses(t, []broken{
		{"never opened", Break, without(isOpen(1)), "opened before use"},
		{"opened too late", Clean, openLast, "opened before use"},
		{"close of an unknown stream", Clean, add(closedAt(7, 500)), "opened before use"},
		{"opened twice", Clean, add(open(1, methodWatch)), "opened once"},
		{"closed twice", Clean, add(closedAt(1, 500), closedAt(1, 500)), "closed once"},
		{"first message missing", Clean, change(2, 1, func(m *record.Message) { m.Pos = 2 }), "no gap in pos"},
		{"gap", Clean, change(1, 3, func(m *record.Message) { m.Pos = 4 }), "no gap in pos: want pos 3"},
		{"same pos twice", Clean, add(answer(1, 3, 6, 5)), "no gap in pos"},
		{"a request is missing", Clean, add(plain(2, record.DirRequest, 3, 6)), "no gap in pos"},
		{"arrives before the one ahead", Clean, change(1, 3, func(m *record.Message) { m.TIn = at(1.5) }), "times never go back"},
		{"leaves before it arrives", Clean, change(1, 3, func(m *record.Message) { m.TOut = at(4) }), "times never go back"},
		{"overtakes the one ahead", Twin, change(1, 4, func(m *record.Message) { m.TOut = at(5.2) }), "order on a stream"},
	})
}

func TestUnsentMessages(t *testing.T) {
	refuses(t, []broken{
		{"stream still open", Clean, change(1, 3, unsent), "hidden, or its stream closed"},
		{"a later one was sent", Clean, both(add(answer(2, 2, 5, 5), answer(2, 3, 5, 5), closedAt(2, 6)),
			change(2, 2, unsent)), "hidden, or its stream closed"},
	})
	// Unsent at the end of a closed stream is fine, with events_out written either way.
	for _, events := range []record.Events{nil, {ghostDelete}} {
		l := goodClean()
		add(answer(2, 2, 5, 5, ghostDelete), closedAt(2, 6))(&l)
		change(2, 2, func(m *record.Message) { unsent(m); m.EventsOut = events })(&l)
		if _, err := Check(l, wants[Clean]); err != nil {
			t.Errorf("events_out %v: %v", events, err)
		}
	}
}

func TestNothingAlteredThatTheFlagDidNotClaim(t *testing.T) {
	refuses(t, []broken{
		{"other bytes", Clean, change(1, 3, func(m *record.Message) { m.HashOut = "bb" }), "hash_in equals hash_out"},
		{"request changed", Break, add(func() record.Message {
			m := plain(2, record.DirRequest, 2, 6)
			m.HashOut = "bb"
			return m
		}()), "hash_in equals hash_out"},
		{"held with other bytes", Twin, change(1, 3, func(m *record.Message) { m.HashOut = "bb" }), "hash_in equals hash_out"},
		{"event gone", Clean, change(1, 3, func(m *record.Message) { m.EventsOut = nil }), "events in equal events out"},
		{"event gone from a held one", Twin, change(1, 3, func(m *record.Message) { m.EventsOut = nil }), "events in equal events out"},
		{"event made up in an unsent one", Clean, both(add(closedAt(2, 7), answer(2, 2, 6, 5)),
			change(2, 2, func(m *record.Message) { unsent(m); m.EventsOut = record.Events{keepPut} })), "events in equal events out"},
		{"request marked", Clean, add(func() record.Message {
			m := plain(2, record.DirRequest, 2, 6)
			m.Did = record.DidHeld
			return m
		}()), "only a watch response"},
		{"watch response not decoded", Break, change(1, 4, func(m *record.Message) { m.WatchResponse = nil }), "every watch response is decoded"},
		{"watch fields on a compaction", Clean, change(8, 1, func(m *record.Message) { m.WatchResponse = &record.WatchResponse{} }), "every watch response is decoded"},
		{"hid nothing", Break, change(1, 2, func(m *record.Message) { m.Did, m.HashOut = record.DidHid, "cc" }), "hid takes events out"},
		{"hid added an event", Break, change(2, 2, func(m *record.Message) { m.EventsOut = record.Events{ghostPut} }), "hid takes events out"},
		{"hid all and sent the rest", Break, change(1, 3, func(m *record.Message) { m.TOut, m.HashOut = at(5)+10, "cc" }), "empty response"},
		{"hid part, bytes unchanged", Break, change(2, 2, func(m *record.Message) { m.HashOut = m.HashIn }), "hid changes the bytes"},
		{"hid part, never sent", Break, change(2, 2, unsent), "hidden, or its stream closed"},
	})
}

// A message that was not sent, because all of it was hidden, has others behind it on its
// stream. Those must be looked at too.
func TestTheHiddenRevisionBehindAnEmptiedMessage(t *testing.T) {
	refuses(t, []broken{
		{"sent after all", Break, add(answer(1, 5, 6, 6, ghostDelete)), "in nobody's events_out"},
	})
}
