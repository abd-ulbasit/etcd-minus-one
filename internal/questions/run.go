package questions

import (
	"errors"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	keep  = "keep"
	ghost = "ghost"
)

func ours(name string) bool { return name == keep || name == ghost }

// run is an observation that has no hole: everything the questions need is there.
type run struct {
	writes   []record.Write  // of keep and ghost, in order
	answers  []record.Answer // all of them, also those outside the rounds
	watches  [3][]record.Watch
	opens    [3]record.Watch
	restarts []record.Restart
	restart  record.Restart
	rounds   []round
	deleted  record.Write // the delete of ghost
}

// readRun refuses a run that cannot be judged, and says why.
func readRun(o record.Observation) (*run, error) {
	if o.Run.Part != record.PartB {
		return nil, fmt.Errorf("the file is of part %q, not of run B", o.Run.Part)
	}
	r := &run{}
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
	for _, check := range []func() error{r.checkWrites, r.groupRounds, r.checkWatches, r.checkCauses, r.checkRounds} {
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
		if !l.OK {
			return fmt.Errorf("a %s failed at %d: %s", l.How, l.Start, l.Error)
		}
		if l.End < l.Start {
			return fmt.Errorf("times go back: a %s ends at %d, before it starts", l.How, l.End)
		}
		r.answers = append(r.answers, l)
		return checkObjects(l)
	case record.Watch:
		return r.addWatch(l)
	case record.Restart:
		if l.Ready < l.Start {
			return errors.New("times go back: the restart is ready before it starts")
		}
		r.restarts = append(r.restarts, l)
		return nil
	}
	return fmt.Errorf("a line of an unknown kind: %T", line)
}

// addWrite relies on the client having one write under way at a time.
func (r *run) addWrite(w record.Write) error {
	switch {
	case !w.OK:
		return fmt.Errorf("the %s of %s failed: %s", w.Op, w.Name, w.Error)
	case w.End < w.Start:
		return fmt.Errorf("times go back: the %s of %s ends before it starts", w.Op, w.Name)
	case !ours(w.Name):
		return nil
	case len(r.writes) > 0 && w.Start < r.writes[len(r.writes)-1].End:
		return fmt.Errorf("times go back: the %s of %s starts before the write before it ended", w.Op, w.Name)
	case w.Op != record.OpDelete && w.Version == "":
		return fmt.Errorf("the %s of %s has no version", w.Op, w.Name)
	}
	r.writes = append(r.writes, w)
	return nil
}

// checkObjects refuses an answer we could not turn into one version per name.
func checkObjects(a record.Answer) error {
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
	return nil
}

// checkWrites wants the writes of the workload. Without them there is nothing to check.
func (r *run) checkWrites() error {
	first := map[string]string{} // name to the first thing done to it
	updated := false             // keep, after the delete of ghost: the later message
	for _, w := range r.writes {
		if first[w.Name] == "" {
			first[w.Name] = w.Op
		}
		switch {
		case w.End >= r.restart.Start:
			return fmt.Errorf("the %s of %s did not end before the restart", w.Op, w.Name)
		case w.Name == ghost && w.Op == record.OpDelete && r.deleted.Op == "":
			r.deleted = w
		case w.Name == keep && w.Op == record.OpUpdate && r.deleted.Op != "":
			updated = true
		}
	}
	switch {
	case first[keep] != record.OpCreate || first[ghost] != record.OpCreate:
		return errors.New("keep and ghost were not both created first")
	case r.deleted.Op == "":
		return errors.New("ghost was never deleted")
	case !updated:
		return errors.New("keep was not updated after the delete of ghost")
	}
	return nil
}
