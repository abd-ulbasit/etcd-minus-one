package table

import (
	"testing"
)

const (
	atLeast = "at least 4 rows can count"
	fewer   = "fewer than 4 rows can count"
)

// threeRows is nine rows of which three can count, one for each question that counts.
func threeRows() []Set {
	sets := nineRows()
	breaksSay(sets, 1, 1, no)
	breaksSay(sets, 2, 2, no)
	breaksSay(sets, 8, 4, no)
	return sets
}

func TestTheStopRule(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		more func([]Set)
		want string
	}{
		"three rows":         {func([]Set) {}, fewer},
		"four rows":          {func(s []Set) { breaksSay(s, 9, 1, no) }, atLeast},
		"five rows":          {func(s []Set) { breaksSay(s, 9, 1, no); breaksSay(s, 7, 2, no) }, atLeast},
		"question 3 alone":   {func(s []Set) { breaksSay(s, 9, 3, no) }, fewer},
		"cannot judge":       {func(s []Set) { breaksSay(s, 9, 1, cannot) }, fewer},
		"two of three":       {func(s []Set) { answer(s, 9, 0, 1, no); answer(s, 9, 2, 1, no) }, fewer},
		"a no in each break": {func(s []Set) { answer(s, 9, 0, 1, no); answer(s, 9, 1, 2, no); answer(s, 9, 2, 1, no) }, fewer},
		"a no of the twins": {func(s []Set) {
			for run := 3; run < 6; run++ {
				answer(s, 9, run, 1, no)
			}
		}, fewer},
		"a slow twin beside a no": {func(s []Set) { breaksSay(s, 9, 1, no); answer(s, 9, 4, 2, no) }, fewer},
		"a slow twin takes a row away": {func(s []Set) {
			breaksSay(s, 9, 1, no)
			answer(s, 8, 3, 1, no)
		}, fewer},
	} {
		sets := threeRows()
		c.more(sets)
		if got := StopRule(sets); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
