package questions

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// beganAfter says whether v began after w had ended, so that nothing but that order is possible. Two
// writes of no length at one time are at once.
func beganAfter(v, w record.Write) bool { return v.Start >= w.End && v.End > w.Start }

// checkWrites wants the writes of the workload. Without them there is nothing to check.
func (r *run) checkWrites() error {
	// In a row with two writes at once the file may have them in either order. Elsewhere the
	// client has one write under way at a time, and the file is in that order.
	if slices.Contains(r.row.Steps, rows.TwoUpdates) {
		slices.SortStableFunc(r.writes, func(a, b record.Write) int { return cmp.Compare(a.Start, b.Start) })
	}
	first := map[string]string{} // name to the first thing done to it
	marks := map[string]bool{}   // name and mark: a mark used twice would not say which write is there
	for _, w := range r.writes {
		if first[w.Name] == "" {
			first[w.Name] = w.Op
		}
		if w.End >= r.restart.Start {
			return fmt.Errorf("the %s of %s did not end before the restart", w.Op, w.Name)
		}
		if w.Mark != "" && marks[w.Name+" "+w.Mark] {
			return fmt.Errorf("two writes of %s have the mark %s", w.Name, w.Mark)
		}
		marks[w.Name+" "+w.Mark] = true
	}
	if first[keep] != record.OpCreate || first[ghost] != record.OpCreate {
		return errors.New("keep and ghost were not both created first")
	}
	return nil
}

// checkOverlaps lets no write start before an earlier one ended, but for the two of the row.
func (r *run) checkOverlaps() error {
	for i, w := range r.writes {
		for _, v := range r.writes[:i] {
			if w.Start < v.End && r.pair != [2]record.Write{v, w} {
				return fmt.Errorf("times go back: the %s of %s starts before the write before it ended", w.Op, w.Name)
			}
		}
	}
	return nil
}
