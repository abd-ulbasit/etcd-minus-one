package questions

import (
	"errors"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkSecond wants watch 3 of format 2: open after the row's last step and before the next update
// of keep, open until the restart, and seen in at least one quiet round.
func (r *run) checkSecond() error {
	if !r.v2 {
		return nil
	}
	if len(r.watches[3]) == 0 {
		return errors.New("watch 3, of the second client, never opened")
	}
	switch open := r.opens[3].T; {
	case open <= r.lastStep:
		return errors.New("watch 3 opened before the last step of the row had ended")
	case open >= r.later.Start:
		return errors.New("watch 3 opened too late: not before the next update of keep")
	}
	if err := r.closedByRestart(3); err != nil {
		return err
	}
	compared := func(rd round) bool {
		return rd.start >= r.opens[3].T && rd.end <= r.restart.Start && r.quiet(rd)
	}
	if !slices.ContainsFunc(r.rounds, compared) {
		return errors.New("no full round in a quiet time after watch 3 opened")
	}
	return nil
}

// missedBySecond is when the first write began that watch 3 never got although nothing newer
// reached it either, or 0. Such a watch may only be late. A write reached it in its OPEN, by its
// version, or as a change.
func (r *run) missedBySecond() int64 {
	if len(r.watches[3]) == 0 {
		return 0
	}
	reached := slices.DeleteFunc(slices.Clone(r.writes), func(w record.Write) bool {
		listed := w.Version != "" && named(r.opens[3].Objects)[w.Name] == w.Version
		return !listed && !slices.ContainsFunc(r.watches[3], func(e record.Watch) bool { return Causes(w, e) })
	})
	for _, w := range r.writes {
		covers := func(v record.Write) bool { return v == w || beganAfter(v, w) }
		if !slices.ContainsFunc(reached, covers) {
			return w.Start
		}
	}
	return 0
}
