package questions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// addWatch keeps the lines of each watch. The one OPEN comes first, CLOSED comes last, and time
// does not go back.
func (r *run) addWatch(w record.Watch) error {
	// Watch 3 is the second client, which only format 2 has.
	switch {
	case r.v2 && (w.Watch < 1 || w.Watch > 3):
		return fmt.Errorf("watch %d is not 1, 2 or 3", w.Watch)
	case !r.v2 && w.Watch != 1 && w.Watch != 2:
		return fmt.Errorf("watch %d is not 1 or 2", w.Watch)
	}
	lines := r.watches[w.Watch]
	if len(lines) > 0 && lines[len(lines)-1].Type == record.TypeClosed {
		return fmt.Errorf("watch %d has a %s after its CLOSED", w.Watch, w.Type)
	}
	switch w.Type {
	case record.TypeOpen:
		if len(lines) > 0 {
			return fmt.Errorf("watch %d opened twice, or after its first event", w.Watch)
		}
		r.opens[w.Watch] = w
		if err := r.checkMarked(w.Objects); err != nil {
			return fmt.Errorf("the OPEN of watch %d: %w", w.Watch, err)
		}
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

// checkWatches wants watch 1 open from before the row's change to the restart, and watch 2 from after
// the restart to the last round.
func (r *run) checkWatches() error {
	for n := 1; n <= 2; n++ {
		if len(r.watches[n]) == 0 {
			return fmt.Errorf("watch %d never opened", n)
		}
	}
	first, second := r.opens[1].T, r.opens[2].T
	switch {
	case first >= r.change.Start:
		return fmt.Errorf("watch 1 opened too late: not before the %s", r.change.Op)
	case second < r.restart.Ready:
		return errors.New("watch 2 opened before the restart was over")
	}
	for _, w := range r.writes {
		// Such a write may or may not be in the list the watch began from.
		if w.Start <= first && first <= w.End {
			return fmt.Errorf("watch 1 opened during the %s of %s", w.Op, w.Name)
		}
	}
	if err := r.closedByRestart(1); err != nil {
		return err
	}
	// The second watch is cancelled at the end of the run, so only an end before that counts.
	return r.endedBefore(2, r.rounds[len(r.rounds)-1].end+1)
}

// closedByRestart is for the watches that the restart ends, 1 and 3. Still open when watch 2
// opens, such a watch outlived the server it watched.
func (r *run) closedByRestart(n int) error {
	if end := r.watches[n][len(r.watches[n])-1]; end.Type != record.TypeClosed || end.T > r.opens[2].T {
		return fmt.Errorf("watch %d had not closed when watch 2 opened", n)
	}
	return r.endedBefore(n, r.restart.Start)
}

// checkCauses refuses a change that a watch showed before its write had begun. All times are from
// one clock. A version did not exist before its write, so for a create or update the recording is
// wrong. A delete has no version: an early one may also be a delete nobody asked for. We cannot
// tell which, so it is not judged either. Watch 2 is not looked at: it opens after the last write.
func (r *run) checkCauses() error {
	for _, e := range slices.Concat(r.watches[1], r.watches[3]) {
		// The writes are in time order, so the first that could have caused it began first.
		i := slices.IndexFunc(r.writes, func(w record.Write) bool { return Causes(w, e) })
		if i >= 0 && e.T < r.writes[i].Start {
			return fmt.Errorf("the watch shows %s %s at %d, before that write began: "+
				"a wrong clock, or for a delete a change nobody asked for", e.Type, e.Name, e.T)
		}
	}
	return nil
}

func (r *run) endedBefore(n int, t int64) error {
	for _, w := range r.watches[n] {
		if (w.Type == record.TypeClosed || w.Type == record.TypeError) && w.T < t {
			return fmt.Errorf("watch %d closed early: %s at %d", n, w.Type, w.T)
		}
	}
	return nil
}
