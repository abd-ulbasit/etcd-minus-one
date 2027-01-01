package cluster

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// id says which object is meant: the same name in two resources is two objects.
type id struct{ resource, name string }

// written is a write with its version as a number, so that 1000 is above 999.
type written struct {
	Write
	number *big.Int
}

// run is a run whose files fit together. What is missing in single steps is found by hole.
type run struct {
	row      rows.ClusterRow
	requests []record.Request
	rounds   []record.Round
	pairs    []record.Pair
	restarts []record.Step // of the API server, then of the kubelet
	outages  []record.Outage
	history  map[id][]written      // all confirmed writes, by object
	ours     map[id][]record.Write // our requests, for the rule of the marks
	// firstRequest begins step 1. lastRequest is when the last one of ours was answered, without
	// the one that EndWrite finds.
	firstRequest, lastRequest int64
	// What happened to the programs and to keep, over the whole run.
	troubles  []trouble
	restarted [steps][]Restart
}

// readRun refuses a run of which no step can be judged, and says why.
func readRun(c record.Cluster, writes []Write, row rows.ClusterRow) (*run, error) {
	r := &run{row: row, history: map[id][]written{}, ours: map[id][]record.Write{}}
	end := EndWrite(c.Lines)
	for i, line := range c.Lines {
		r.add(line)
		if q, ok := line.(record.Request); ok && i != end {
			r.lastRequest = max(r.lastRequest, q.End)
		}
	}
	// Each check may rely on the ones before it.
	for _, check := range []func() error{
		func() error { return r.addWrites(writes) },
		r.checkRequests, r.checkRestarts, r.checkOutages, r.checkRounds, r.checkAnswers,
	} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	r.followPrograms()
	r.readBeforeStops()
	r.followKeep()
	return r, nil
}

func (r *run) add(line record.ClusterLine) {
	switch l := line.(type) {
	case record.Request:
		r.requests = append(r.requests, l)
	case record.Round:
		r.rounds = append(r.rounds, l)
	case record.Pair:
		r.pairs = append(r.pairs, l)
	case record.Step:
		r.restarts = append(r.restarts, l)
	case record.Outage:
		r.outages = append(r.outages, l)
	}
}

// addWrites takes the list of writes. A line that we could not place would drop out of the rules
// without a sound, so it is refused.
func (r *run) addWrites(writes []Write) error {
	resources := []string{record.ResourcePods, record.ResourceConfigMaps, record.ResourceStatefulSets,
		record.ResourceDeployments}
	for _, w := range writes {
		number, ok := numberOf(w.Version)
		switch {
		case !slices.Contains(resources, w.Resource):
			return fmt.Errorf("a write of %s is of the unknown resource %q", w.Name, w.Resource)
		case !ok:
			return fmt.Errorf("a write of %s %s has the version %q, which is no number", w.Resource, w.Name, w.Version)
		case w.Confirmed < w.Asked:
			return fmt.Errorf("times go back: a write of %s %s is confirmed before it was asked", w.Resource, w.Name)
		}
		key := id{w.Resource, w.Name}
		r.history[key] = append(r.history[key], written{w, number})
	}
	return nil
}

// numberOf reads a version. Only digits: SetString alone would take a sign too.
func numberOf(version string) (*big.Int, bool) {
	if strings.Trim(version, "0123456789") != "" {
		return nil, false
	}
	return new(big.Int).SetString(version, 10)
}

// checkRequests wants our requests, all confirmed, and each in the list of writes. Without that
// the list is of another run, or a write went past one of the logs.
func (r *run) checkRequests() error {
	if len(r.requests) == 0 {
		return errors.New("there is no request of ours")
	}
	r.firstRequest = r.requests[0].Start
	for _, q := range r.requests {
		if !q.OK {
			return fmt.Errorf("the %s of %s %s failed: %s", q.Op, q.Resource, q.Name, q.Error)
		}
		key := id{q.Resource, q.Name}
		// A delete may be answered without a version.
		if q.Version != "" && !r.answered(key, q) {
			return fmt.Errorf("our %s of %s %s at version %s is not in the list of writes",
				q.Op, q.Resource, q.Name, q.Version)
		}
		r.firstRequest = min(r.firstRequest, q.Start)
		r.ours[key] = append(r.ours[key], record.Write{
			Start: q.Start, End: q.End, Op: q.Op, Name: q.Name, Mark: q.Mark, Version: q.Version})
	}
	return nil
}

// answered finds the write of our request in the list: it has the version and was asked during the
// request, because in row 7 a version can come twice. Our client may have the answer some
// microseconds before the time in the audit log. From then on the write is confirmed: without this,
// an answer asked in between could lack it and be called right.
func (r *run) answered(key id, q record.Request) bool {
	i := slices.IndexFunc(r.history[key], func(w written) bool {
		return w.Version == q.Version && w.Asked >= q.Start && w.Asked <= q.End
	})
	if i < 0 {
		return false
	}
	w := &r.history[key][i]
	w.Confirmed = min(w.Confirmed, q.End)
	return true
}

// checkRestarts wants the two restarts that make the three steps.
func (r *run) checkRestarts() error {
	var what []string
	last := r.firstRequest
	for _, s := range r.restarts {
		what = append(what, s.What)
		if s.Start < last || s.Ready < s.Start {
			return fmt.Errorf("times go back: the restart of the %s at %d", s.What, s.Start)
		}
		last = s.Ready
	}
	if !slices.Equal(what, []string{record.StepAPIServer, record.StepKubelet}) {
		return fmt.Errorf("the restarts are %q, not of the API server and then of the kubelet", what)
	}
	return nil
}

// checkOutages wants the stops of etcd that the row has, in the first step, each with its pair.
func (r *run) checkOutages() error {
	var what, paired []string
	last := int64(0)
	for _, o := range r.outages {
		what = append(what, o.What)
		if o.Start < last || o.Ready < o.Start {
			return fmt.Errorf("times go back: the outage %s at %d", o.What, o.Start)
		}
		last = o.Ready
	}
	for _, p := range r.pairs {
		paired = append(paired, p.Outage)
	}
	switch {
	case len(what) > 0 && !slices.Equal(what, r.row.BreakOutages) && !slices.Equal(what, r.row.TwinOutages):
		return fmt.Errorf("row %d does not stop etcd like this: %q", r.row.Number, what)
	case !slices.Equal(what, paired):
		return fmt.Errorf("the outages %q have the pairs %q, not one each", what, paired)
	case last > r.restarts[0].Start:
		return errors.New("an outage did not end before the restart of the API server")
	}
	return nil
}

// checkRounds wants rounds in their order, about the object of this row.
func (r *run) checkRounds() error {
	object := r.row.Object
	ended := int64(0)
	for _, rd := range r.rounds {
		if rd.Start < ended || rd.End < rd.Start {
			return fmt.Errorf("times go back: the round at %d", rd.Start)
		}
		ended = rd.End
		if s, ok := r.partlyIn(rd); ok {
			return fmt.Errorf("the round at %d lies partly inside a stop or restart of ours at %d and partly outside",
				rd.Start, s.start)
		}
		if rd.Before.Objects.Resource != object.Resource {
			return fmt.Errorf("the round at %d lists %s, not %s", rd.Start, rd.Before.Objects.Resource, object.Resource)
		}
		for _, get := range rd.Gets {
			if get.Resource != record.ResourcePods && (get.Resource != object.Resource || get.Name != object.Name) {
				return fmt.Errorf("the round at %d gets %s %s, not the object of the row", rd.Start, get.Resource, get.Name)
			}
		}
	}
	return nil
}

// partlyIn gives a stop of ours that a round lies neither wholly inside nor wholly outside of. Such
// a round has lists that failed or that come after the stop. What it saw before the stop could then
// not be held against them, and a wrong answer would go unseen.
func (r *run) partlyIn(rd record.Round) (stop, bool) {
	for _, s := range r.stops() {
		inside := rd.Start >= s.start && rd.End <= s.ready
		outside := rd.End <= s.start || rd.Start >= s.ready
		if !inside && !outside {
			return s, true
		}
	}
	return stop{}, false
}

// checkAnswers wants every get, list and reading inside its round, and none that ends before it
// starts. The gets and lists of a pair are in no round.
func (r *run) checkAnswers() error {
	for _, rd := range r.rounds {
		for _, a := range append(askedIn(rd), rd.Node.Asked, rd.Programs.Asked) {
			if a.Start < rd.Start || a.End < a.Start || a.End > rd.End {
				return fmt.Errorf("times go back: a get, list or reading at %d in the round at %d", a.Start, rd.Start)
			}
		}
	}
	for _, p := range r.pairs {
		for _, a := range []record.Asked{p.List.Asked, p.Get.Asked} {
			if a.End < a.Start {
				return fmt.Errorf("times go back: a get or list of a pair ends before it starts, at %d", a.Start)
			}
		}
	}
	return nil
}
