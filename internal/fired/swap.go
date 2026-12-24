package fired

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The break of row 2: every watch that was sent the change and the next one of its key got
// them in the other order, and nothing else moved. That no other message left early is
// checked with the order of every stream: only a marked message may.
func checkSwap(x index, seen sightings) error {
	if seen.next == 0 {
		return fmt.Errorf("rule: the next change of the key was seen: nothing of %s after revision %d",
			seen.key, seen.revision)
	}
	if err := checkHeldFromChange(x, seen); err != nil {
		return err
	}
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.Did != record.DidSwapped {
				continue
			}
			if err := checkSwapped(seen, m); err != nil {
				return fmt.Errorf("stream %d, pos %d: %w", m.Stream, m.Pos, err)
			}
		}
	}
	return checkSwappedForAll(x, seen)
}

// checkSwapped is for one marked message: it left as it was, or with the two changes of it
// in each other's place.
func checkSwapped(seen sightings, m record.Message) error {
	i := slices.IndexFunc(m.EventsIn, seen.isTarget)
	j := slices.IndexFunc(m.EventsIn, seen.isNext)
	if i < 0 && j < 0 {
		return fmt.Errorf("rule: only the change and the next one are swapped")
	}
	if slices.Equal(m.EventsIn, m.EventsOut) {
		if m.TOut != 0 && m.HashIn != m.HashOut {
			return fmt.Errorf("rule: hash_in equals hash_out when no event moved")
		}
		return nil
	}
	if m.TOut == 0 && len(m.EventsOut) == 0 {
		return nil
	}
	switch {
	case i < 0 || j < 0 || !slices.Equal(exchanged(m.EventsIn, i, j), m.EventsOut):
		return fmt.Errorf("rule: the two changes change places, and nothing else does")
	case m.TOut != 0 && m.HashIn == m.HashOut:
		return fmt.Errorf("rule: a swap in one message changes the bytes")
	}
	return nil
}

// exchanged is the events with those at i and j in each other's place.
func exchanged(events record.Events, i, j int) record.Events {
	out := slices.Clone(events)
	out[i], out[j] = out[j], out[i]
	return out
}

type watch struct {
	stream int
	id     int64
}

// checkSwappedForAll reads what each watch was sent, in the order it was sent.
func checkSwappedForAll(x index, seen sightings) error {
	sent := map[watch][]int64{} // the revisions of the two changes
	var watches []watch         // in the order of the log, so that the same log gives the same error
	for _, f := range x.order {
		for _, m := range inOrderSent(seen, x.flows[f]) {
			if m.WatchResponse == nil || m.TOut == 0 {
				continue
			}
			w := watch{m.Stream, m.Watch}
			for _, e := range m.EventsOut {
				if seen.isTarget(e) || seen.isNext(e) {
					if _, known := sent[w]; !known {
						watches = append(watches, w)
					}
					sent[w] = append(sent[w], e.Revision)
				}
			}
		}
	}
	found := false
	for _, w := range watches {
		got := sent[w]
		if !slices.Contains(got, seen.revision) || !slices.Contains(got, seen.next) {
			continue
		}
		found = true
		if !slices.Equal(got, []int64{seen.next, seen.revision}) {
			return fmt.Errorf("rule: every watch that was sent both changes got them swapped: "+
				"stream %d, watch %d got revisions %v", w.stream, w.id, got)
		}
	}
	if !found {
		return fmt.Errorf("rule: a watch was sent both changes, %d and %d", seen.revision, seen.next)
	}
	return nil
}

// inOrderSent sorts the messages of a stream by the time they left. Two can leave in the
// same microsecond: then the mark says which went first.
func inOrderSent(seen sightings, messages []record.Message) []record.Message {
	rank := func(m record.Message) int {
		if m.Did == record.DidSwapped && !seen.carriedBy(m) {
			return 0
		}
		return 1
	}
	sorted := slices.Clone(messages)
	slices.SortStableFunc(sorted, func(a, b record.Message) int {
		return cmp.Or(cmp.Compare(a.TOut, b.TOut), cmp.Compare(rank(a), rank(b)))
	})
	return sorted
}
