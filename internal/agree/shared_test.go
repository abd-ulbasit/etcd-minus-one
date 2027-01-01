package agree

import (
	"testing"
	"time"
)

// The Compact calls of a run begin before the time that is asked about and go on after it. Those
// calls are left out. They neither end the count nor make a pair with a call inside.
func TestOnlyCallsInsideTheTimeMakeAPair(t *testing.T) {
	const from, to = 10, 20
	for _, c := range []struct {
		name    string
		minutes []int64
		between int
		found   bool
	}{
		{"none", nil, 0, false},
		{"all before", []int64{0, 5}, 0, false},
		{"all after", []int64{21, 26}, 0, false},
		{"one inside, 5 minutes after one before", []int64{7, 12}, 1, false},
		{"one inside, 5 minutes before one after", []int64{18, 23}, 1, false},
		{"a pair inside", []int64{11, 16}, 2, true},
		{"a pair on both ends and one between", []int64{10, 15, 20}, 3, true},
		{"a pair inside, with one before and one after", []int64{6, 11, 16, 21}, 2, true},
		{"two inside that are too close", []int64{11, 12}, 2, false},
		{"two inside that are too far apart", []int64{11, 19}, 2, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var times []int64
			for _, m := range c.minutes {
				times = append(times, m*time.Minute.Microseconds())
			}
			between, found := FiveMinutesApart(times, from*time.Minute.Microseconds(), to*time.Minute.Microseconds())
			if between != c.between || found != c.found {
				t.Errorf("got %d, %v, want %d, %v", between, found, c.between, c.found)
			}
		})
	}
}

// The first call inside has none before it, also when its own time is 5 minutes.
func TestOneCallIsNoPair(t *testing.T) {
	if between, found := FiveMinutesApart([]int64{5 * time.Minute.Microseconds()}, 0, 20*time.Minute.Microseconds()); between != 1 || found {
		t.Errorf("got %d, %v, want 1, false", between, found)
	}
}
