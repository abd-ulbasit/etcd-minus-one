package fired

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The break of row 3: every watch that was sent the change got it twice, in one message.
func checkDouble(x index, seen sightings) error {
	sent := map[watch][]int{} // how often the change was in each message that took it there
	var watches []watch       // in the order of the log, so that the same log gives the same error
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			switch {
			case m.Did == record.DidHeld:
				return fmt.Errorf("rule: in this break nothing is held: stream %d, pos %d", m.Stream, m.Pos)
			case m.Did == record.DidDoubled:
				if err := checkDoubled(seen, m); err != nil {
					return fmt.Errorf("stream %d, pos %d: %w", m.Stream, m.Pos, err)
				}
			}
			if m.WatchResponse == nil || !seen.delivered(m) {
				continue
			}
			w := watch{m.Stream, m.Watch}
			if sent[w] == nil {
				watches = append(watches, w)
			}
			sent[w] = append(sent[w], copies(seen, m.EventsOut))
		}
	}
	for _, w := range watches {
		if !slices.Equal(sent[w], []int{2}) {
			return fmt.Errorf("rule: every watch that was sent the change got it twice, in one message: "+
				"stream %d, watch %d got it %v times, message by message", w.stream, w.id, sent[w])
		}
	}
	if len(watches) == 0 {
		return fmt.Errorf("rule: a watch was sent the change")
	}
	return nil
}

func copies(seen sightings, events record.Events) int {
	n := 0
	for _, e := range events {
		if seen.isTarget(e) {
			n++
		}
	}
	return n
}

// checkDoubled is for one marked message: what left is what came, with copies of the change
// right beside it. A copy further away would also break the order of the events, and a run
// that breaks two promises says nothing about either.
func checkDoubled(seen sightings, m record.Message) error {
	i := slices.IndexFunc(m.EventsIn, seen.isTarget)
	switch {
	case i < 0:
		return fmt.Errorf("rule: only the change is doubled")
	case m.TOut == 0 && len(m.EventsOut) == 0:
		return nil
	}
	added := len(m.EventsOut) - len(m.EventsIn)
	beside := func() record.Events {
		return slices.Insert(slices.Clone(m.EventsIn), i, slices.Repeat(m.EventsIn[i:i+1], added)...)
	}
	switch {
	case added < 1 || !slices.Equal(m.EventsOut, beside()):
		return fmt.Errorf("rule: what left is what came, with copies of the change beside it")
	case m.TOut != 0 && m.HashIn == m.HashOut:
		return fmt.Errorf("rule: doubling changes the bytes: hash_out equals hash_in")
	}
	return nil
}
