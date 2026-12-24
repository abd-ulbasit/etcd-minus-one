package questions

import (
	"errors"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const (
	keep  = "keep"
	ghost = "ghost"
)

func ours(name string) bool { return name == keep || name == ghost }

// run is an observation that has no hole: everything the questions need is there.
type run struct {
	row      rows.Row
	v2       bool            // format 2: marks and the second client
	writes   []record.Write  // of keep and ghost, in the order they started
	answers  []record.Answer // all of them, also those outside the rounds
	watches  [4][]record.Watch
	opens    [4]record.Watch
	restarts []record.Restart
	restart  record.Restart
	outages  []record.Outage
	rounds   []round

	change   record.Write    // the first write of the row's steps
	lastStep int64           // when the last step of the row had ended
	later    record.Write    // the next update of keep after that
	pair     [2]record.Write // the two writes that may overlap, if the row has them

	pageOne record.Answer
	rest    map[string]record.Object // keep and ghost as every page two has to show them
}

// readRun refuses a run that cannot be judged, and says why.
func readRun(o record.Observation, row rows.Row) (*run, error) {
	if o.Run.Part != record.PartB {
		return nil, fmt.Errorf("the file is of part %q, not of run B", o.Run.Part)
	}
	r := &run{row: row, v2: o.Run.Format == record.Format2}
	if !r.v2 && row.Number != 1 {
		return nil, fmt.Errorf("a file of format 1 is judged for row 1 only, not for row %d", row.Number)
	}
	for _, line := range o.Lines {
		if err := r.add(line); err != nil {
			return nil, err
		}
	}
	if len(r.restarts) != 1 {
		return nil, fmt.Errorf("%d restart lines, not 1", len(r.restarts))
	}
	r.restart = r.restarts[0]
	// Each check may rely on the ones before it.
	for _, check := range []func() error{r.checkWrites, r.checkOutages, r.findSteps, r.checkOverlaps,
		r.groupRounds, r.checkPages, r.checkWatches, r.checkCauses, r.checkRounds, r.checkSecond} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// add takes one line, and refuses a request that failed and a time that goes back.
func (r *run) add(line record.ObservationLine) error {
	switch l := line.(type) {
	case record.Write:
		return r.addWrite(l)
	case record.Answer:
		return r.addAnswer(l)
	case record.Watch:
		return r.addWatch(l)
	case record.Restart:
		if l.Ready < l.Start {
			return errors.New("times go back: the restart is ready before it starts")
		}
		r.restarts = append(r.restarts, l)
		return nil
	case record.Outage:
		r.outages = append(r.outages, l)
		return nil
	}
	return fmt.Errorf("a line of an unknown kind: %T", line)
}

func (r *run) addAnswer(a record.Answer) error {
	switch {
	// A page two that is refused because its history is gone is an answer.
	case !a.OK && !expired(a):
		return fmt.Errorf("a %s failed at %d: %s", a.How, a.Start, a.Error)
	case a.End < a.Start:
		return fmt.Errorf("times go back: a %s ends at %d, before it starts", a.How, a.End)
	}
	r.answers = append(r.answers, a)
	return r.checkObjects(a)
}

func (r *run) addWrite(w record.Write) error {
	switch {
	case !w.OK:
		return fmt.Errorf("the %s of %s failed: %s", w.Op, w.Name, w.Error)
	case w.End < w.Start:
		return fmt.Errorf("times go back: the %s of %s ends before it starts", w.Op, w.Name)
	case !ours(w.Name):
		return nil
	case w.Op != record.OpDelete && w.Version == "":
		return fmt.Errorf("the %s of %s has no version", w.Op, w.Name)
	case r.v2 && w.Op != record.OpDelete && w.Mark == "":
		return fmt.Errorf("the %s of %s has no mark", w.Op, w.Name)
	}
	r.writes = append(r.writes, w)
	return nil
}

// checkObjects refuses an answer we could not turn into one version per name.
func (r *run) checkObjects(a record.Answer) error {
	seen := map[string]bool{}
	for _, object := range a.Objects {
		if ours(object.Name) && seen[object.Name] {
			return fmt.Errorf("a %s at %d shows %s twice", a.How, a.Start, object.Name)
		}
		if a.How == record.HowGet && object.Name != a.Name {
			return fmt.Errorf("a get of %s at %d shows %s", a.Name, a.Start, object.Name)
		}
		seen[object.Name] = true
	}
	return r.checkMarked(a.Objects)
}

// checkMarked wants the marks of format 2: an object without them was not looked at.
func (r *run) checkMarked(objects record.Objects) error {
	for _, object := range objects {
		if r.v2 && ours(object.Name) && object.Marks == nil {
			return fmt.Errorf("%s is shown at version %s without its marks", object.Name, object.Version)
		}
	}
	return nil
}
