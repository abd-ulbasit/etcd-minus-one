package questions

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

var didTo = map[string]string{record.OpCreate: "created", record.OpUpdate: "updated", record.OpDelete: "deleted"}

// stepOps is what each step does to ghost. The other steps write nothing.
var stepOps = map[rows.Step][]string{
	rows.Create: {record.OpCreate}, rows.Update: {record.OpUpdate}, rows.Delete: {record.OpDelete},
	rows.TwoUpdates: {record.OpUpdate, record.OpUpdate},
}

// stepWrites is the writes of ghost that are steps of the row, in the order they have in writes. The
// first is the row's change: what the run is about, and where its times start.
func stepWrites(writes []record.Write, row rows.Row) []record.Write {
	ghosts := slices.DeleteFunc(slices.Clone(writes), func(w record.Write) bool { return w.Name != ghost })
	// A row that does not create ghost as a step needs it there before: that create is setup.
	if !slices.Contains(row.Steps, rows.Create) && len(ghosts) > 0 {
		ghosts = ghosts[1:]
	}
	return ghosts
}

// Change finds the row's change in a file. It refuses a file in which ghost is written otherwise than
// the row has it: with one write more, we could not say which one the run was about.
func Change(o record.Observation, row rows.Row) (record.Write, error) {
	writes := o.Writes()
	slices.SortStableFunc(writes, func(a, b record.Write) int { return cmp.Compare(a.Start, b.Start) })
	ghosts := stepWrites(writes, row)
	var ops []string
	for _, step := range row.Steps {
		ops = append(ops, stepOps[step]...)
	}
	for i, op := range ops {
		if i >= len(ghosts) {
			return record.Write{}, fmt.Errorf("ghost was never %s", didTo[op])
		}
		if w := ghosts[i]; w.Op != op {
			return record.Write{}, fmt.Errorf("ghost was %s at %d, where the row has it %s", didTo[w.Op], w.Start, didTo[op])
		}
	}
	switch {
	case len(ops) == 0:
		return record.Write{}, fmt.Errorf("row %d has no step that changes ghost", row.Number)
	case len(ghosts) > len(ops):
		w := ghosts[len(ops)]
		return record.Write{}, fmt.Errorf("ghost was %s at %d, after the last write that row %d has",
			didTo[w.Op], w.Start, row.Number)
	}
	return ghosts[0], nil
}

// findSteps finds the row's steps in the file: the first is the row's change, and the end of the last
// one is what the second client has to wait for.
func (r *run) findSteps() error {
	ghosts := stepWrites(r.writes, r.row)
	if len(ghosts) > 0 {
		r.change = ghosts[0] // the steps below refuse a file in which it is the wrong one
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
			// checkPages looks for both pages, once the rounds are known.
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
// change, the first of them, to another write than the one that is judged.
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
