package fired

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkMessages checks what holds for every run: no message is missing from the log, none
// overtook another, and none was altered or dropped without the flag saying so. The one
// exception: a message the flag marks as moved, in a break, may leave before the change
// and what is behind it.
func (x index) checkMessages(rules flagRules, variant Variant, target sightings) error {
	for _, f := range x.order {
		var in, out int64 // the latest times in this flow
		var ahead int64   // the latest t_out in front of the change
		droppedAt := 0    // pos of the first message that was dropped because its stream closed
		changeAt := 0     // pos of the first message with the change
		for i, m := range x.flows[f] {
			if changeAt == 0 && target.carriedBy(m) {
				changeAt, ahead = m.Pos, out
			}
			passes := changeAt != 0 && variant == Break && rules.passes && m.Did == rules.mark
			floor := out
			if passes {
				floor = ahead
			}
			err := x.checkMessage(m, rules, variant)
			switch {
			case m.Pos != i+1:
				err = fmt.Errorf("rule: no gap in pos: want pos %d", i+1)
			case m.TIn < in || (m.TOut != 0 && m.TOut < m.TIn):
				err = fmt.Errorf("rule: times never go back: t_in %d, t_out %d", m.TIn, m.TOut)
			case m.TOut != 0 && m.TOut < floor:
				err = fmt.Errorf("rule: order on a stream is kept: it left before the one ahead")
			case m.TOut != 0 && droppedAt != 0 && !(passes && droppedAt >= changeAt):
				err = fmt.Errorf("rule: a message not sent was hidden, or its stream closed: "+
					"it was sent after pos %d was not", droppedAt)
			}
			if err != nil {
				return fmt.Errorf("stream %d, %s, pos %d: %w", m.Stream, m.Dir, m.Pos, err)
			}
			in = m.TIn
			out = max(out, m.TOut)
			if m.TOut == 0 && !hidAll(m) && droppedAt == 0 {
				droppedAt = m.Pos
			}
		}
	}
	return nil
}

// hidAll says that the flag cut every event, so there was nothing left to send.
func hidAll(m record.Message) bool {
	return m.Did == record.DidHid && m.WatchResponse != nil && len(m.EventsOut) == 0
}

func (x index) checkMessage(m record.Message, rules flagRules, variant Variant) error {
	// A watch response that was not decoded could hold the change without anyone seeing it here.
	isWatch := m.Dir == record.DirResponse && x.opens[m.Stream].Method == methodWatch
	if isWatch != (m.WatchResponse != nil) {
		return fmt.Errorf("rule: every watch response is decoded, and nothing else has watch fields")
	}
	if m.Did != record.DidNothing && !isWatch && rules.marks[variant] != (callMark{m.Dir, m.Did}) {
		return fmt.Errorf("rule: only a watch response can be touched by the flag: did %q", m.Did)
	}
	if isWatch && m.Did != record.DidNothing && m.Did != record.DidHeld && m.Did != rules.mark {
		return fmt.Errorf("rule: a message has no mark of another row's flag: did %q", m.Did)
	}
	if err := x.checkTimes(m); err != nil {
		return err
	}
	switch m.Did {
	case record.DidHid:
		return checkHid(m)
	case record.DidSwapped, record.DidDoubled:
		// What these may change depends on the target: the break of their row checks it,
		// and a twin or a clean run refuses the mark.
		return nil
	case record.DidAltered:
		// Which field may differ depends on the row, which checks it.
		if m.TOut != 0 && m.HashIn == m.HashOut {
			return fmt.Errorf("rule: altered changes the bytes: hash_out equals hash_in")
		}
		return nil
	}
	return checkUntouched(m)
}

// checkTimes holds a message against the open and close lines of its stream, and against
// blockTimeout. A message has to leave at once, or after a delay that is always below it. So one
// sent later than that was delayed, marked or not. And as every stream closes in the end, a
// close excuses an unsent message only if it came sooner than that.
func (x index) checkTimes(m record.Message) error {
	end, closed := x.closes[m.Stream]
	if m.TIn < x.opens[m.Stream].T || (closed && max(m.TIn, m.TOut) > end.T) {
		return fmt.Errorf("rule: a message comes and goes while its stream is open: t_in %d, t_out %d",
			m.TIn, m.TOut)
	}
	if m.TOut == 0 && !hidAll(m) && (!closed || end.T-m.TIn >= blockTimeout.Microseconds()) {
		return fmt.Errorf("rule: a message not sent was hidden, or its stream closed before it was due")
	}
	// A message that was never sent has t_out 0, so its wait is below 0.
	if m.TOut-m.TIn >= blockTimeout.Microseconds() {
		return fmt.Errorf("rule: a message is sent less than %v after it arrived: t_in %d, t_out %d",
			blockTimeout, m.TIn, m.TOut)
	}
	return nil
}

// checkUntouched is for a message passed on or held: what left is what came.
func checkUntouched(m record.Message) error {
	if m.TOut != 0 && m.HashIn != m.HashOut {
		return fmt.Errorf("rule: hash_in equals hash_out unless the flag hid something")
	}
	if m.TOut != 0 && m.CallIn != nil && !sameCall(m.CallIn, m.CallOut) {
		return fmt.Errorf("rule: a call goes out as it came in unless the flag altered it")
	}
	if m.WatchResponse == nil || slices.Equal(m.EventsIn, m.EventsOut) {
		return nil
	}
	// A message that was never sent may also say that no event left.
	if m.TOut == 0 && len(m.EventsOut) == 0 {
		return nil
	}
	return fmt.Errorf("rule: events in equal events out unless the flag hid something")
}

// sameCall compares the parts, of which each direction has one.
func sameCall(a, b *record.Call) bool {
	if a.CallRequest != nil {
		return *a.CallRequest == *b.CallRequest
	}
	return *a.CallAnswer == *b.CallAnswer
}

func checkHid(m record.Message) error {
	cut, ok := removed(m.EventsIn, m.EventsOut)
	switch {
	case !ok || len(cut) == 0:
		return fmt.Errorf("rule: hid takes events out and changes nothing else")
	case len(m.EventsOut) == 0 && m.TOut != 0:
		return fmt.Errorf("rule: an empty response is not sent, it reads as up to date")
	case m.TOut != 0 && m.HashIn == m.HashOut:
		return fmt.Errorf("rule: hid changes the bytes: hash_out equals hash_in")
	}
	return nil
}

// removed returns the events of in that are not in out. It fails if out is not in with some left out.
func removed(in, out record.Events) (cut []record.Event, ok bool) {
	for _, e := range in {
		if len(out) > 0 && out[0] == e {
			out = out[1:]
			continue
		}
		cut = append(cut, e)
	}
	return cut, len(out) == 0
}
