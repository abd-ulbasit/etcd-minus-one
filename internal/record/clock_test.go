package record

import (
	"strings"
	"testing"
	"time"
)

// A made-up start value stands for a computer's clock that was set after the start:
// the times must follow that start value and the time passed, not the clock of this moment.
func TestClockCountsFromItsStart(t *testing.T) {
	now := time.Now()
	clock := Clock{wall: 1_000_000, start: now}
	if got := clock.At(now.Add(time.Second)); got != 2_000_000 {
		t.Errorf("one second after a start at 1000000 is %d", got)
	}
	// Now counts from the same start. The minute is room for a busy machine.
	if got := clock.Now(); got < 1_000_000 || got > 61_000_000 {
		t.Errorf("now, just after a start at 1000000, is %d", got)
	}
}

func TestNewClock(t *testing.T) {
	before := time.Now().UnixMicro()
	clock := NewClock()
	// Only String shows whether a time.Time still has its monotonic reading: it ends in "m=...".
	if !strings.Contains(clock.start.String(), " m=") {
		t.Errorf("the start %v has no monotonic reading", clock.start)
	}
	if now := clock.Now(); now < before || now > time.Now().Add(time.Second).UnixMicro() {
		t.Errorf("%d is not the time since 1970", now)
	}
}
