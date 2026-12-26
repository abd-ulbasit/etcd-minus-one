package table

import (
	"strings"
	"testing"
)

const (
	atLeast = "at least 4 rows can count"
	fewer   = "fewer than 4 rows can count"
	open    = "no answer"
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
		// docs/PRD.md does not say whether every no of a twin takes its row out. Where the answer turns on
		// that, there is none.
		"a slow twin beside a no": {func(s []Set) { breaksSay(s, 9, 1, no); answer(s, 9, 4, 2, no) }, open},
		"a slow twin of a row that counted": {func(s []Set) {
			breaksSay(s, 9, 1, no)
			answer(s, 8, 3, 3, no)
		}, open},
		"four rows without the slow one": {func(s []Set) {
			breaksSay(s, 9, 1, no)
			breaksSay(s, 7, 2, no)
			answer(s, 7, 4, 2, no)
		}, atLeast},
		"fewer than four with the slow one": {func(s []Set) { answer(s, 8, 3, 1, no) }, fewer},
		"a slow row without a no":           {func(s []Set) { breaksSay(s, 9, 1, no); answer(s, 7, 3, 1, no) }, atLeast},
	} {
		sets := threeRows()
		c.more(sets)
		// A slow row has a written reason here: what a slow twin does to the count is what is tried.
		why := map[int]string{}
		for _, set := range sets {
			if set.slow() {
				why[set.Row.Number] = "why"
			}
		}
		got, err := stopRule(sets, why)
		if err != nil && strings.Contains(err.Error(), "docs/PRD.md does not say") {
			got += open
		}
		if (err != nil) != (c.want == open) || got != c.want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

// What verdict table refuses, the stop rule does not answer: a twin with a no to question 3 alone would
// otherwise take its row out of the count without a word.
func TestTheStopRuleAnswersOnlyWhereThereIsATable(t *testing.T) {
	t.Parallel()
	sets := threeRows()
	breaksSay(sets, 9, 1, no)
	if got, err := StopRule(sets); err != nil || got != atLeast {
		t.Errorf("%q %v", got, err)
	}
	answer(sets, 9, 3, 3, no)
	if got, err := StopRule(sets); err == nil || got != "" || !strings.Contains(err.Error(), "row 9: a twin") {
		t.Errorf("%q %v", got, err)
	}
}
