package questions

import (
	"maps"
	"slices"
)

// How a run healed.
const (
	Alone     = "alone"
	ByRestart = "by the restart"
	Never     = "never"
)

// Healed says from which round on all rounds are right, and what stands before it.
type Healed struct {
	How   string // Alone, ByRestart, Never, or "" when no round was wrong
	Round int    // the first round from which all are right, 0 for Never
}

func (r *run) healed() Healed {
	last := -1 // the last wrong round
	for i, rd := range r.rounds {
		if !r.right(rd) {
			last = i
		}
	}
	switch {
	case last < 0:
		return Healed{}
	case last == len(r.rounds)-1:
		return Healed{How: Never}
	}
	next := r.rounds[last+1]
	if r.watchAt(r.rounds[last]) == 1 && r.watchAt(next) == 2 {
		return Healed{How: ByRestart, Round: next.number}
	}
	return Healed{How: Alone, Round: next.number}
}

// right says whether a round broke none of questions 1, 2 and 4.
func (r *run) right(rd round) bool {
	for _, a := range rd.answers {
		if r.wrong(a) != "" || r.wrongPage(a) != "" {
			return false
		}
	}
	if !r.quiet(rd) {
		return true
	}
	gets, list, err := r.shown(rd)
	differs := func(c copied) bool { return !maps.Equal(list.answer, c.objects) }
	return err == nil && maps.Equal(gets, list.answer) && !slices.ContainsFunc(list.copies, differs)
}
