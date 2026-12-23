package questions

import (
	"errors"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// addWatch keeps the lines of each watch. The one OPEN comes first, and time does not go back.
func (r *run) addWatch(w record.Watch) error {
	if w.Watch != 1 && w.Watch != 2 {
		return fmt.Errorf("watch %d is not 1 or 2", w.Watch)
	}
	lines := r.watches[w.Watch]
	switch w.Type {
	case record.TypeOpen:
		if len(lines) > 0 {
			return fmt.Errorf("watch %d opened twice, or after its first event", w.Watch)
		}
		r.opens[w.Watch] = w
	case record.TypeAdded, record.TypeModified, record.TypeDeleted, record.TypeBookmark,
		record.TypeError, record.TypeClosed:
		if len(lines) == 0 {
			return fmt.Errorf("watch %d has a %s before its OPEN", w.Watch, w.Type)
		}
		if w.T < lines[len(lines)-1].T {
			return fmt.Errorf("times go back on watch %d at %d", w.Watch, w.T)
		}
	default:
		return fmt.Errorf("watch %d has a line of unknown type %q", w.Watch, w.Type)
	}
	r.watches[w.Watch] = append(lines, w)
	return nil
}

// checkWatches wants watch 1 open from before the delete to the restart, and watch 2 from after
// the restart to the last round.
func (r *run) checkWatches() error {
	for n := 1; n <= 2; n++ {
		if len(r.watches[n]) == 0 {
			return fmt.Errorf("watch %d never opened", n)
		}
	}
	first, second := r.opens[1].T, r.opens[2].T
	switch {
	case first >= r.deleted.Start:
		return errors.New("watch 1 opened too late: not before the delete")
	case second < r.restart.Ready:
		return errors.New("watch 2 opened before the restart was over")
	}
	for _, w := range r.writes {
		// Such a write may or may not be in the list the watch began from.
		if w.Start <= first && first <= w.End {
			return fmt.Errorf("watch 1 opened during the %s of %s", w.Op, w.Name)
		}
	}
	// The second watch is cancelled at the end of the run, so only an end before that counts.
	lastRound := r.rounds[len(r.rounds)-1].end
	if err := r.endedBefore(1, r.restart.Start); err != nil {
		return err
	}
	return r.endedBefore(2, lastRound+1)
}

func (r *run) endedBefore(n int, t int64) error {
	for _, w := range r.watches[n] {
		if (w.Type == record.TypeClosed || w.Type == record.TypeError) && w.T < t {
			return fmt.Errorf("watch %d closed early: %s at %d", n, w.Type, w.T)
		}
	}
	return nil
}
