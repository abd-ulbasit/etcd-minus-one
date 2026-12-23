package record

import "time"

// Clock gives the times in the files: microseconds since 1970, taken from one start time plus
// the monotonic clock. So they never go back within one program, even if the computer's clock is set.
type Clock struct {
	wall  int64     // microseconds since 1970 at the start
	start time.Time // the start again, for its monotonic reading
}

// NewClock takes the start time.
func NewClock() Clock {
	start := time.Now()
	return Clock{wall: start.UnixMicro(), start: start}
}

// Now is the time of this moment.
func (c Clock) Now() int64 { return c.At(time.Now()) }

// At is the time of t, which must come from time.Now, or from adding to such a value.
func (c Clock) At(t time.Time) int64 { return c.wall + t.Sub(c.start).Microseconds() }
