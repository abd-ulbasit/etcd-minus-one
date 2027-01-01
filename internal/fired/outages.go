package fired

import (
	"cmp"
	"math"
	"slices"

	"google.golang.org/grpc/codes"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// outages are the times at which etcd stopped, as the log shows it: a stream that etcd had
// answered, so it was open there, ended Unavailable, and later a call succeeded. Ends with no
// such call between them are one stop. A call that only failed had no open stream.
//
// In a cluster a stop ends hundreds of streams, one after the other. A call that began after the
// first of them may still have been answered by the etcd that was stopping. So there the later
// call must begin when no stream is left that was open at the first end. This counts no more
// stops than the rule without it. A stream that outlives a stop hides the stops it outlives.
func (x index) outages() []int64 {
	var ends []int64
	for stream, c := range x.closes {
		if c.Ending != nil && c.Ending.StatusIn == codes.Unavailable.String() &&
			len(x.flows[flow{stream, record.DirResponse}]) > 0 {
			ends = append(ends, c.Ending.TIn)
		}
	}
	slices.Sort(ends)
	succeeded, closed := x.successes(), x.closedBy()
	var stops []int64
	var back int64 // when a call had succeeded again after the latest stop
	for _, end := range ends {
		if end <= back {
			continue
		}
		over := end // when the stopping etcd can have answered nothing more
		if x.cluster {
			over = closed(end)
		}
		if again, found := succeeded(over); found {
			stops, back = append(stops, end), again
		}
	}
	return stops
}

// side is for a search of the first time above t. To search for t+1 would not do: a time can be the
// highest number there is, which stands for never.
func side(at, t int64) int {
	if at > t {
		return 1
	}
	return -1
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
		after, _ := slices.BinarySearchFunc(calls, t, func(c call, t int64) int { return side(c.began, t) })
		if after == len(calls) {
			return 0, false
		}
		return calls[after].answered, true
	}
}

// closedBy gives, for a time at which a stream ended, when the last of the streams that were open
// then was closed. One that never closed is open for ever.
func (x index) closedBy() func(t int64) int64 {
	type span struct{ opened, closed int64 }
	spans := make([]span, 0, len(x.opens))
	for stream, o := range x.opens {
		s := span{o.T, math.MaxInt64}
		if c, closed := x.closes[stream]; closed {
			s.closed = c.T
		}
		spans = append(spans, s)
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.opened, b.opened) })
	// closed becomes the latest close of the stream and of all opened before it. A stream closed
	// before t does not change that: the one that ended at t was closed at t or later.
	for i := 1; i < len(spans); i++ {
		spans[i].closed = max(spans[i].closed, spans[i-1].closed)
	}
	return func(t int64) int64 {
		// Never 0: the stream that ended at t was opened before.
		after, _ := slices.BinarySearchFunc(spans, t, func(s span, t int64) int { return side(s.opened, t) })
		return spans[after-1].closed
	}
}
