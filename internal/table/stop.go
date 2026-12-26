package table

// The stop rule of the PRD: with fewer than 4 rows that show something a user would notice, the work
// stops after milestone 2.

import (
	"errors"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
)

// enough is how many rows have to count.
const enough = 4

// StopRule is one line without a row or a count, because it is asked before the table is read. It gives
// no answer where there is no table: a slow twin without its written reason would else take its row out
// of the count without a word.
//
// A row whose twin looks bad may show slowness only, and docs/PRD.md does not say whether every no of a
// twin makes it so. So there is an answer only where it is the same with all those rows and without
// them. Elsewhere the PRD has to say first.
func StopRule(sets []Set) (string, error) { return stopRule(sets, reasons) }

func stopRule(sets []Set, reasons map[int]string) (string, error) {
	if err := checkReasons(sets, reasons); err != nil {
		return "", err
	}
	without, with := 0, 0
	for _, set := range sets {
		if !set.noWhereItCounts() {
			continue
		}
		with++
		if !set.slow() {
			without++
		}
	}
	switch {
	case without >= enough:
		return "at least 4 rows can count", nil
	case with < enough:
		return "fewer than 4 rows can count", nil
	}
	return "", errors.New("docs/PRD.md does not say whether a row with a slow twin can count, " +
		"and the answer turns on it")
}

// noWhereItCounts says that question 1, 2 or 4 is no in all three breaks.
func (s Set) noWhereItCounts() bool {
	return slices.ContainsFunc([]int{1, 2, 4}, s.noInAllBreaks)
}

func (s Set) noInAllBreaks(number int) bool {
	return !slices.ContainsFunc(s.of(fired.Break), func(run agree.Facts) bool {
		return question(number)(run) != questions.No.String()
	})
}
