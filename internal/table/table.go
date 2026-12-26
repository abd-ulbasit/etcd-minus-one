// Package table writes docs/TABLE.md from the run folders of all nine rows, and answers the stop
// rule of the PRD. Every verdict is that of package agree. This package only groups the folders by
// row, refuses a set that is not whole, and puts what agree found into words.
//
// It exists so that no number or answer in the table is copied by hand. If it were wrong, a cell could
// stand for runs that differ, a slow twin could read like a broken promise, or a row could be missing
// without a word.
package table

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// runsPerRow is three breaks, three twins and three clean runs.
const runsPerRow = 9

// Set is the nine runs of one row, as judged.
type Set struct {
	Row  rows.Row
	Runs []agree.Facts // the breaks, the twins, the clean runs, each by ID
	// Blocking are the reasons of agree that no table may be written over.
	Blocking []string
	Signals  []noticed.Row
	Alerts   map[string][]string // the alerts that name a metric of Signals
}

// judge gives the verdict on the folders of one row.
type judge func(rows.Row, []string) Set

// judged asks package agree. rulesDir holds the alert rules, or is "" when there is none to look in.
func judged(rulesDir string) judge {
	return func(row rows.Row, dirs []string) Set {
		a := agree.AgreeRow(row, dirs, rulesDir)
		set := Set{Row: row, Blocking: a.Blocking()}
		for _, run := range a.Runs {
			set.Runs = append(set.Runs, run.Facts())
		}
		if len(set.Blocking) > 0 {
			return set
		}
		found, rules, err := a.Compared(rulesDir)
		if err != nil {
			set.Blocking = []string{err.Error()}
			return set
		}
		set.Signals, set.Alerts = found, alertsOf(found, rulesDir, rules)
		return set
	}
}

// alertsOf gives the alerts that name each metric of found. Without a rules folder no metric gets an
// entry: an entry means "looked up", and the table says "none" for an empty one.
func alertsOf(found []noticed.Row, rulesDir string, rules noticed.Rules) map[string][]string {
	alerts := map[string][]string{}
	for _, s := range found {
		if s.Kind == noticed.Metric && rulesDir != "" {
			alerts[s.Name] = rules.Naming(s.Name)
		}
	}
	return alerts
}

// Read judges the run folders and gives the nine rows, or every reason why there is no table. The
// errors tell no answer: they may end up in the log of a public job.
func Read(dirs []string, rulesDir string) ([]Set, error) { return collect(dirs, judged(rulesDir)) }

func collect(dirs []string, judgeRow judge) ([]Set, error) {
	byRow, problems := grouped(dirs)
	var sets []Set
	for _, row := range rows.All() {
		found := byRow[row.Number]
		if len(found) != runsPerRow {
			problems = append(problems, fmt.Errorf("row %d has %d runs, want %d", row.Number, len(found), runsPerRow))
			continue
		}
		set := judgeRow(row, found)
		if n := len(set.Blocking); n > 0 {
			problems = append(problems, fmt.Errorf(
				"row %d: verdict agree refuses these runs, %d reasons: verdict agree -o FILE %d FOLDER... tells them",
				row.Number, n, row.Number))
		}
		slices.SortFunc(set.Runs, func(a, b agree.Facts) int {
			return cmp.Or(cmp.Compare(order(a.Variant), order(b.Variant)), cmp.Compare(a.ID, b.ID))
		})
		sets = append(sets, set)
	}
	// Only now: a set that was refused may hold runs that say nothing.
	if len(problems) == 0 {
		problems = append(problems, ownRuns(sets), oneValue(sets, "commit in all rows",
			func(f agree.Facts) string { return f.Commit }),
			oneValue(sets, "Kubernetes version in all runs", func(f agree.Facts) string { return f.Kubernetes }))
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return sets, nil
}

// grouped puts each folder to the row that its want.json names. A folder of no row is a problem: left
// out in silence it would be a run that nobody judged.
func grouped(dirs []string) (map[int][]string, []error) {
	var numbers []int
	for _, row := range rows.All() {
		numbers = append(numbers, row.Number)
	}
	byRow := map[int][]string{}
	var problems []error
	// Sorted, so that agree and its reasons see one order whatever order was given.
	for _, dir := range slices.Sorted(slices.Values(dirs)) {
		number := runfolder.RowOf(dir, numbers)
		if number == 0 {
			problems = append(problems, fmt.Errorf("%s: want.json names no row", strings.TrimSuffix(dir, "/")))
			continue
		}
		byRow[number] = append(byRow[number], dir)
	}
	return byRow, problems
}

// ownRuns wants every run to stand for one row only. agree looks for a run given twice within a row,
// and rows with the same steps have runs that look alike. A copy under another ID still has the time of
// the change.
func ownRuns(sets []Set) error {
	ids, times := map[string]int{}, map[int64]int{}
	var problems []error
	for _, set := range sets {
		n := set.Row.Number
		for _, run := range set.Runs {
			if other, twice := ids[run.ID]; twice && other != n {
				problems = append(problems, fmt.Errorf("rows %d and %d both have a run with ID %q", other, n, run.ID))
			}
			if other, twice := times[run.ChangedAt]; twice && other != n {
				problems = append(problems, fmt.Errorf(
					"rows %d and %d each have a run that changed ghost in the same microsecond: they are one run", other, n))
			}
			ids[run.ID], times[run.ChangedAt] = n, n
		}
	}
	return errors.Join(problems...)
}

// order is the place of a variant in the table.
func order(v fired.Variant) int {
	return slices.Index([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, v)
}

// oneValue wants every run of every row to say the same, and something.
func oneValue(sets []Set, what string, of func(agree.Facts) string) error {
	var values []string
	for _, set := range sets {
		for _, run := range set.Runs {
			values = append(values, of(run))
		}
	}
	slices.Sort(values)
	values = slices.Compact(values)
	if len(values) == 1 && values[0] != "" {
		return nil
	}
	return fmt.Errorf("want one %s, got %q", what, values)
}
