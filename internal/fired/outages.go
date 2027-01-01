package fired

import (
	"cmp"
	"slices"

	"google.golang.org/grpc/codes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// outages are the times at which etcd stopped, as the log shows it: a stream that etcd had
// answered, so it was open there, ended Unavailable, and later a call succeeded. Ends with no
// such call between them are one stop. A call that only failed had no open stream.
//
// minus has one connection to etcd, so one stop ends all streams within milliseconds, and a call
// that begins in that time is not answered: so it was in the published runs of row 7. If
// one were answered, one stop would count as two.
func (x index) outages() []int64 {
	var ends []int64
	for stream, c := range x.closes {
		if c.Ending != nil && c.Ending.StatusIn == codes.Unavailable.String() &&
			len(x.flows[flow{stream, record.DirResponse}]) > 0 {
			ends = append(ends, c.Ending.TIn)
		}
	}
	slices.Sort(ends)
	succeeded := x.successes()
	var stops []int64
	var back int64 // when a call had succeeded again after the latest stop
	for _, end := range ends {
		if end <= back {
			continue
		}
		if again, found := succeeded(end); found {
			stops, back = append(stops, end), again
		}
	}
	return stops
}

// successes gives, for a time, when the first call that began after it was answered. One that was
// already under way may have been answered by the etcd that was stopping.
func (x index) successes() func(t int64) (int64, bool) {
	type call struct{ began, answered int64 }
	var calls []call
	for _, c := range x.clientCalls() {
		if c.answered() {
			calls = append(calls, call{c.request.TIn, c.answer.TIn})
		}
	}
	slices.SortFunc(calls, func(a, b call) int { return cmp.Compare(a.began, b.began) })
	// answered becomes the earliest answer of the call and of all that began after it.
	for i := len(calls) - 2; i >= 0; i-- {
		calls[i].answered = min(calls[i].answered, calls[i+1].answered)
	}
	return func(t int64) (int64, bool) {
		after, _ := slices.BinarySearchFunc(calls, t+1, func(c call, t int64) int { return cmp.Compare(c.began, t) })
		if after == len(calls) {
			return 0, false
		}
		return calls[after].answered, true
	}
}
