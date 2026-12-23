package record

import "time"

// Clock gives the times in the files: microseconds since 1970, taken from one start time plus
// the monotonic clock. So they never go back within one program, even if the computer's clock is set.
type Clock struct{ start time.Time }

// NewClock takes the start time.
func NewClock() Clock { return Clock{start: time.Now()} }

// Now is the time of this moment.
func (c Clock) Now() int64 { return c.At(time.Now()) }

// At is the time of t, which must come from time.Now, or from adding to such a value.
func (c Clock) At(t time.Time) int64 { return c.start.UnixMicro() + t.Sub(c.start).Microseconds() }
