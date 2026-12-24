package questions

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// longestOutage is how long the client tries a get and a list after etcd is stopped. From the PRD.
const longestOutage = int64(60 * time.Second / time.Microsecond)

// checkOutages wants the stops of etcd that the row has: none, or all of the break or the twin.
// An outage begins with the stop and ends with a get and a list that both succeed.
func (r *run) checkOutages() error {
	if len(r.outages) == 0 {
		return nil
	}
	var what []string
	for _, o := range r.outages {
		what = append(what, o.What)
	}
	if !slices.Equal(what, r.row.BreakOutages) && !slices.Equal(what, r.row.TwinOutages) {
		return fmt.Errorf("row %d does not stop etcd like this: %q", r.row.Number, what)
	}
	ended := int64(0)
	for _, o := range r.outages {
		if err := r.checkOutage(o, ended); err != nil {
			return fmt.Errorf("the outage %s at %d: %w", o.What, o.Start, err)
		}
		ended = o.Ready
	}
	return nil
}

func (r *run) checkOutage(o record.Outage, ended int64) error {
	switch {
	case o.Ready < o.Start || o.Start < ended:
		return errors.New("times go back")
	case o.Ready-o.Start > longestOutage:
		return errors.New("it took more than 60 seconds")
	case o.Ready > r.restart.Start:
		return errors.New("it did not end before the restart")
	}
	for _, a := range r.answers {
		if a.End > o.Start && a.Start < o.Ready {
			return fmt.Errorf("a %s at %d was asked during it", a.How, a.Start)
		}
	}
	for _, w := range r.writes {
		if w.End > o.Start && w.Start < o.Ready {
			return fmt.Errorf("the %s of %s was under way during it", w.Op, w.Name)
		}
	}
	return r.checkPair(o.Ready)
}

// checkPair wants the first two answers from ready on to be the get of ghost and the list that ended
// the outage. They are outside the rounds, and judged like any other answer. They are done before
// anything else happens: else they may be the pair of a later outage, and this one's is missing.
func (r *run) checkPair(ready int64) error {
	next := r.answersFrom(ready)
	if len(next) >= 2 && isPair(next[0], next[1]) && max(next[0].End, next[1].End) <= r.nextAfter(ready) {
		return nil
	}
	return errors.New("no get and list right after it")
}

// answersFrom is the answers asked at t or later, in the order they were asked.
func (r *run) answersFrom(t int64) []record.Answer {
	next := slices.DeleteFunc(slices.Clone(r.answers), func(a record.Answer) bool { return a.Start < t })
	slices.SortStableFunc(next, func(a, b record.Answer) int { return cmp.Compare(a.Start, b.Start) })
	return next
}

func isPair(a, b record.Answer) bool {
	if a.How == record.HowList {
		a, b = b, a
	}
	return a.Round == 0 && b.Round == 0 && a.How == record.HowGet && a.Name == ghost && b.How == record.HowList
}

// nextAfter is when the next write, stop or restart from ready on begins.
func (r *run) nextAfter(ready int64) int64 {
	next := r.restart.Start
	for _, w := range r.writes {
		if w.Start >= ready {
			next = min(next, w.Start)
		}
	}
	for _, o := range r.outages {
		if o.Start >= ready {
			next = min(next, o.Start)
		}
	}
	return next
}
