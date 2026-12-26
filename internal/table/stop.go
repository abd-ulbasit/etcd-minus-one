package table

// The stop rule of the PRD: with fewer than 4 rows that show something a user would notice, the work
// stops after milestone 2.

import (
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
func StopRule(sets []Set) (string, error) { return stopRule(sets, reasons) }

func stopRule(sets []Set, reasons map[int]string) (string, error) {
	if err := checkReasons(sets, reasons); err != nil {
		return "", err
	}
	counting := 0
	for _, set := range sets {
		if set.counts() {
			counting++
		}
	}
	if counting >= enough {
		return "at least 4 rows can count", nil
	}
	return "fewer than 4 rows can count", nil
}

// counts says that question 1, 2 or 4 is no in all three breaks. A row whose twin looks bad too does
// not count, with a written reason or without: "If the twin looks as bad as the break, the row shows
// slowness, not a broken promise" (docs/PRD.md), and the rows that count show a broken one.
func (s Set) counts() bool {
	if s.slow() {
		return false
	}
	for _, number := range []int{1, 2, 4} {
		if s.noInAllBreaks(number) {
			return true
		}
	}
	return false
}

func (s Set) noInAllBreaks(number int) bool {
	return !slices.ContainsFunc(s.of(fired.Break), func(run agree.Facts) bool {
		return question(number)(run) != questions.No.String()
	})
}
