package questions

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Question 4, for a row that pages through a list: page one is asked once, before the row's update of
// ghost, and page two, with the token of page one, again in every round after it. A right page two
// shows the past: the rest of the list as it was at page one. So questions 1 and 2 do not look at it.

func paged(row rows.Row) bool { return slices.Contains(row.Steps, rows.PageOne) }

// Expired says whether a page was refused because its history is gone. For a page two that is an
// answer, not a failure.
func Expired(a record.Answer) bool { return a.Expired != nil && *a.Expired }

// PageRule is the rule of question 4 for the page twos of this file: what one shows that it must not,
// or "". It is exported for package agree, which looks at single answers, as with Wrong. In a file
// where it cannot be worked out what page two has to show, it says "": JudgeRow answers "cannot
// judge" about such a file, and agree refuses that.
func PageRule(o record.Observation) func(record.Answer) string {
	nothing := func(record.Answer) string { return "" }
	answers := o.Answers()
	i := slices.IndexFunc(answers, func(a record.Answer) bool { return a.How == record.HowPage && a.Page == 1 })
	if i < 0 {
		return nothing
	}
	writes := slices.DeleteFunc(o.Writes(), func(w record.Write) bool { return !ours(w.Name) })
	slices.SortStableFunc(writes, func(a, b record.Write) int { return cmp.Compare(a.Start, b.Start) })
	r := &run{writes: writes, pageOne: answers[i]}
	if r.findRest() != nil {
		return nothing
	}
	return r.wrongPage
}

// checkPages wants page one and every page two where the row has them, and no page anywhere else.
// It also works out what every page two has to show.
func (r *run) checkPages() error {
	var ones []record.Answer
	for _, a := range r.answers {
		switch {
		case a.How != record.HowPage:
		case !paged(r.row):
			return fmt.Errorf("a page at %d: row %d has no pages", a.Start, r.row.Number)
		case a.Page == 1:
			ones = append(ones, a)
		case a.Round == 0:
			return fmt.Errorf("page two at %d is outside the rounds", a.Start)
		}
	}
	if !paged(r.row) {
		return nil
	}
	if len(ones) != 1 {
		return fmt.Errorf("%d of page one, not 1", len(ones))
	}
	r.pageOne = ones[0]
	if err := r.checkPageOne(); err != nil {
		return err
	}
	return r.checkPageTwos()
}

// checkPageOne wants a page one that question 1 has something to look at, asked before the update, and
// that leaves something of ours for page two to show.
func (r *run) checkPageOne() error {
	one := r.pageOne
	named := func(o record.Object) bool { return ours(o.Name) }
	switch {
	case !slices.ContainsFunc(one.Objects, named):
		return fmt.Errorf("page one at %d shows neither keep nor ghost: refused, or empty", one.Start)
	case one.End >= r.change.Start:
		return fmt.Errorf("page one did not end before the %s of ghost", r.change.Op)
	}
	if err := r.findRest(); err != nil {
		return err
	}
	// Against an empty rest, a page two with current data and an empty one would both be a yes.
	if len(r.rest) == 0 {
		return fmt.Errorf("page one at %d leaves nothing of ours: page two has nothing to show", one.Start)
	}
	return nil
}

// findRest works out what every page two has to show: what was there at page one and is not on it.
func (r *run) findRest() error {
	held, err := r.heldAtPageOne()
	if err != nil {
		return err
	}
	for _, o := range r.pageOne.Objects {
		delete(held, o.Name)
	}
	r.rest = held
	return nil
}

// heldAtPageOne is keep and ghost as the confirmed writes had left them when page one was asked. A
// write under way at that time may or may not be in the list, and then nothing says what page two
// must show. The writes of this row do not overlap each other, so they are in order.
func (r *run) heldAtPageOne() (map[string]record.Object, error) {
	held := map[string]record.Object{}
	for _, w := range r.writes {
		switch {
		case w.Start > r.pageOne.End:
		case w.End >= r.pageOne.Start:
			return nil, fmt.Errorf("the %s of %s was under way at page one", w.Op, w.Name)
		case w.Op == record.OpDelete:
			delete(held, w.Name)
		default:
			// A create finds nothing here: it is the first, or a delete came before it.
			marks := slices.Clone(held[w.Name].Marks)
			marks = append(marks, w.Mark)
			slices.Sort(marks) // as a file has them
			held[w.Name] = record.Object{Name: w.Name, Version: w.Version, Marks: marks}
		}
	}
	return held, nil
}

// checkPageTwos wants one page two in every round that began when page one had ended, and none before:
// its token comes from page one.
func (r *run) checkPageTwos() error {
	for _, rd := range r.rounds {
		found, due := 0, 0
		for _, a := range rd.answers {
			if a.How == record.HowPage {
				found++
			}
		}
		if rd.start >= r.pageOne.End {
			due = 1
		}
		if found != due {
			return fmt.Errorf("round %d has %d of page two, not %d", rd.number, found, due)
		}
	}
	return nil
}

// pages is question 4, or nil for a row without pages. checkRounds wants rounds after the update and
// after the restart, and each of those has its page two, so a yes has looked at some.
func (r *run) pages() *Result {
	if !paged(r.row) {
		return nil
	}
	for _, rd := range r.rounds {
		for _, a := range rd.answers {
			if reason := r.wrongPage(a); reason != "" {
				return &Result{No, reason}
			}
		}
	}
	return &Result{Verdict: Yes}
}

// wrongPage says what a page two shows that it must not, or "". Refused as expired is a right answer.
// Any other answer than a page two is right here.
func (r *run) wrongPage(a record.Answer) string {
	if a.Page != 2 || Expired(a) { // only a page has a number
		return ""
	}
	if a.Version != r.pageOne.Version {
		return fmt.Sprintf("page two at %d shows the list at version %s, page one at %s",
			a.Start, a.Version, r.pageOne.Version)
	}
	for _, name := range []string{keep, ghost} {
		want, got := r.rest[name], objectNamed(a.Objects, name)
		if got.Version != want.Version || !slices.Equal(got.Marks, want.Marks) {
			return fmt.Sprintf("page two at %d shows %s %v, where the rest of the list has %s %v",
				a.Start, told(name, got.Version), got.Marks, told(name, want.Version), want.Marks)
		}
	}
	return ""
}
