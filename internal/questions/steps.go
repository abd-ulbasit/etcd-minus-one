package questions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

var didTo = map[string]string{record.OpCreate: "created", record.OpUpdate: "updated", record.OpDelete: "deleted"}

// findSteps finds the row's steps in the file: its first write of ghost is the change that the run
// is about, and the end of its last step is what the second client has to wait for.
func (r *run) findSteps() error {
	ghosts := slices.DeleteFunc(slices.Clone(r.writes), func(w record.Write) bool { return w.Name != ghost })
	// A row that does not create ghost as a step needs it there before: that create is setup.
	if !slices.Contains(r.row.Steps, rows.Create) {
		ghosts = ghosts[1:]
	}
	for _, step := range r.row.Steps {
		var err error
		switch step {
		case rows.Create:
			_, err = r.take(&ghosts, record.OpCreate)
		case rows.Update:
			_, err = r.take(&ghosts, record.OpUpdate)
		case rows.Delete:
			_, err = r.take(&ghosts, record.OpDelete)
		case rows.TwoUpdates:
			err = r.takePair(&ghosts)
		case rows.PutBack:
			err = r.putBack()
		case rows.Get:
			err = r.getAfter()
		case rows.PageOne:
			// The row is about page two, and nothing here looks for either page yet.
			err = fmt.Errorf("row %d: pages are not judged yet", r.row.Number)
		default:
			err = fmt.Errorf("row %d has the step %q, which is not looked for", r.row.Number, step)
		}
		if err != nil {
			return err
		}
	}
	i := slices.IndexFunc(r.writes, func(w record.Write) bool {
		return w.Name == keep && w.Op == record.OpUpdate && w.Start >= r.lastStep
	})
	if i < 0 {
		return fmt.Errorf("keep was not updated after the last step of row %d", r.row.Number)
	}
	r.later = r.writes[i]
	return nil
}

// take wants the next write of ghost to be of this kind: one that is passed over would move the row's
// change, which is the first one found here, to a later write.
func (r *run) take(ghosts *[]record.Write, op string) (record.Write, error) {
	i := slices.IndexFunc(*ghosts, func(w record.Write) bool { return w.Op == op })
	if i < 0 {
		return record.Write{}, fmt.Errorf("ghost was never %s", didTo[op])
	}
	w := (*ghosts)[0]
	if i > 0 {
		return record.Write{}, fmt.Errorf("ghost was %s at %d, where the row has it %s", didTo[w.Op], w.Start, didTo[op])
	}
	*ghosts = (*ghosts)[1:]
	if r.change.Op == "" {
		r.change = w
	}
	r.lastStep = max(r.lastStep, w.End)
	return w, nil
}

func (r *run) takePair(ghosts *[]record.Write) error {
	for i := range r.pair {
		w, err := r.take(ghosts, record.OpUpdate)
		if err != nil {
			return err
		}
		r.pair[i] = w
	}
	return nil
}

// putBack ends with the second outage. A clean run has none, and there the create is the last step.
func (r *run) putBack() error {
	if len(r.outages) == 0 {
		return nil
	}
	put := r.outages[len(r.outages)-1]
	if put.Start < r.lastStep {
		return errors.New("etcd was put back before the create of ghost had ended")
	}
	r.lastStep = put.Ready
	return nil
}

// getAfter ends with the get of ghost that the client asks right after its update. It is the next
// request of all: the second client asks a get of ghost too, later, and that one does not count.
func (r *run) getAfter() error {
	next := r.answersFrom(r.lastStep)
	if len(next) == 0 || next[0].Round != 0 || next[0].How != record.HowGet || next[0].Name != ghost {
		return errors.New("there is no get of ghost right after its update")
	}
	r.lastStep = next[0].End
	return nil
}
