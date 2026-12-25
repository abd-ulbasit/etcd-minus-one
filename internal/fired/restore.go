package fired

import (
	"fmt"
	"slices"

	"google.golang.org/grpc/codes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// restoredKey is the key that row 7 creates between the two stops. The row has no flag, so no
// target says it: docs/milestones/2.md does.
const restoredKey = "/registry/configmaps/default/ghost"

// checkRestore is for row 7. minus has no flag and alters nothing: lab/etcd.sh stops etcd, copies
// its folder, and after the create stops it again and puts a copy back. The break puts back the
// old copy, so etcd goes back to a revision from before the create. The twin puts back a copy
// made after the second stop, so nothing is lost. A clean run does neither.
func checkRestore(x index, variant Variant, _ string, _ int64) (Report, error) {
	create, err := x.confirmedCreate(restoredKey)
	if err != nil {
		return Report{}, err
	}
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

// outages are the times at which etcd stopped, as the log shows it: a stream that etcd had
// answered, so it was open there, ended Unavailable, and later a call succeeded. Ends with no
// such call between them are one stop. A call that only failed had no open stream.
func (x index) outages() []int64 {
	var ends []int64
	for stream, c := range x.closes {
		if c.Ending != nil && c.Ending.StatusIn == codes.Unavailable.String() &&
			len(x.flows[flow{stream, record.DirResponse}]) > 0 {
			ends = append(ends, c.Ending.TIn)
		}
	}
	slices.Sort(ends)
	var stops []int64
	var back int64 // when a call had succeeded again after the latest stop
	for _, end := range ends {
		if end <= back {
			continue
		}
		if again, found := x.firstSuccessAfter(end); found {
			stops, back = append(stops, end), again
		}
	}
	return stops
}

// firstSuccessAfter is when the first call that began after the time was answered. One that was
// already under way may have been answered by the etcd that was stopping.
func (x index) firstSuccessAfter(t int64) (int64, bool) {
	var answers []int64
	for _, c := range x.clientCalls() {
		if c.request.TIn > t && c.answered() {
			answers = append(answers, c.answer.TIn)
		}
	}
	if len(answers) == 0 {
		return 0, false
	}
	return slices.Min(answers), true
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

// checkNeverBack compares each answer with those that etcd had given before the call began.
func (x index) checkNeverBack() error {
	calls := x.clientCalls()
	for _, later := range calls {
		revision := later.lowest()
		for _, earlier := range calls {
			if revision > 0 && revision < earlier.told().Revision && earlier.answer.TIn < later.request.TIn {
				return fmt.Errorf("rule: no call is told a lower revision than an answer before it began: "+
					"stream %d was told %d, stream %d had %d",
					later.stream, revision, earlier.stream, earlier.told().Revision)
			}
		}
	}
	return nil
}
