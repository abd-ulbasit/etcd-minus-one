package fired

import (
	"cmp"
	"fmt"
	"slices"
)

// restoredKey is the key that row 7 of milestone 2 creates between the two stops. The row has no
// flag, so no target says it: docs/milestones/2.md does. In a cluster the row names its Pod.
const restoredKey = "/registry/configmaps/default/ghost"

// checkRestore is for row 7. minus has no flag and alters nothing: lab/etcd.sh stops etcd, copies
// its folder, and after the create stops it again and puts a copy back. The break puts back the
// old copy, so etcd goes back to a revision from before the create. The twin puts back a copy
// made after the second stop, so nothing is lost. A clean run does neither.
func checkRestore(x index, variant Variant, made string, _ int64) (Report, error) {
	create, err := x.confirmedCreate(made)
	if err != nil {
		return Report{}, err
	}
	// A clean run wants no stop. The rule of a cluster for one stop counts fewer, so there it could
	// only hide one: a stream that was never closed would hide every later stop.
	x.cluster = x.cluster && variant != Clean
	stops := x.outages()
	switch {
	case variant == Clean && len(stops) != 0:
		return Report{}, fmt.Errorf("rule: in a clean run etcd did not stop: it stopped at %d", stops)
	case variant != Clean && len(stops) != 2:
		return Report{}, fmt.Errorf("rule: etcd stopped twice and calls succeeded after each: stopped at %d", stops)
	case variant != Clean && stops[1] <= create.answer.TOut:
		return Report{}, fmt.Errorf("rule: etcd stopped the second time after the create was confirmed: "+
			"at %d, confirmed at %d", stops[1], create.answer.TOut)
	}
	if variant == Break {
		err = x.checkWentBack(create)
	} else {
		err = x.checkNeverBack()
	}
	if err != nil {
		return Report{}, err
	}
	return reportOf(x, create), nil
}

// A header may say revision 0, which means that nothing was said. Such a message is passed over.

// lowest is the lowest revision that a message of the answer says, 0 if none says one.
func (c unary) lowest() int64 {
	var said []int64
	for _, part := range c.answers {
		if revision := part.CallIn.CallAnswer.Revision; revision > 0 {
			said = append(said, revision)
		}
	}
	if len(said) == 0 {
		return 0
	}
	return slices.Min(said)
}

func (x index) checkWentBack(create unary) error {
	for _, c := range x.clientCalls() {
		revision := c.lowest()
		if c.request.TIn > create.answer.TOut && c.answered() &&
			revision > 0 && revision < create.told().Revision {
			return nil
		}
	}
	return fmt.Errorf("rule: a call begun after the create was confirmed is told a lower revision than %d",
		create.told().Revision)
}

// checkNeverBack compares each answer with those that etcd had given before the call began. A real
// log has many calls, so it sorts the answers once and keeps the highest revision up to each.
func (x index) checkNeverBack() error {
	calls := x.clientCalls()
	type answered struct {
		at, revision int64
		stream       int
	}
	earlier := make([]answered, 0, len(calls))
	for _, c := range calls {
		earlier = append(earlier, answered{c.answer.TIn, c.told().Revision, c.stream})
	}
	slices.SortStableFunc(earlier, func(a, b answered) int { return cmp.Compare(a.at, b.at) })
	for i := 1; i < len(earlier); i++ {
		if earlier[i-1].revision > earlier[i].revision {
			earlier[i].revision, earlier[i].stream = earlier[i-1].revision, earlier[i-1].stream
		}
	}
	for _, later := range calls {
		revision := later.lowest()
		before, _ := slices.BinarySearchFunc(earlier, later.request.TIn,
			func(a answered, t int64) int { return cmp.Compare(a.at, t) })
		if revision > 0 && before > 0 && revision < earlier[before-1].revision {
			return fmt.Errorf("rule: no call is told a lower revision than an answer before it began: "+
				"stream %d was told %d, stream %d had %d",
				later.stream, revision, earlier[before-1].stream, earlier[before-1].revision)
		}
	}
	return nil
}
