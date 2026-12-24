package fired

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The break of row 4: progress at or above the change left while the change was held, then
// the change left. Only that makes "you are up to date" untrue when it is said.
func checkEarly(x index, seen sightings) error {
	for _, f := range x.order {
		for _, m := range x.flows[f] {
			if m.Did == record.DidOvertook && len(m.EventsIn) > 0 {
				return fmt.Errorf("rule: only a message without events overtakes: stream %d, pos %d",
					m.Stream, m.Pos)
			}
		}
	}
	if err := checkHeldFromChange(x, seen); err != nil {
		return err
	}
	for _, f := range x.order {
		messages := x.flows[f]
		for i, held := range messages {
			if held.Did != record.DidHeld || !seen.carriedBy(held) {
				continue
			}
			for _, p := range messages[i+1:] {
				// A held message that was never sent has t_out 0, so nothing left before it.
				if p.Did == record.DidOvertook && p.TOut != 0 && p.TOut <= held.TOut &&
					progressPast(seen, held, p) {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("rule: progress at or above revision %d left while the change was held, "+
		"and then the change left", seen.revision)
}
