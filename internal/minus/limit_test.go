package minus

import (
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
)

// A twin that holds for less than the limit must not raise it, or a real run could hold a message
// for longer than internal/fired accepts and go on.
func TestOnlyADelayThatReachesTheLimitRaisesIt(t *testing.T) {
	twin := func(late time.Duration) *breaks.Break {
		return breaks.New(breaks.Flag{Name: "skip-change", Type: "DELETE", Key: ghost, Late: late})
	}
	for name, c := range map[string]struct {
		set  time.Duration
		flag *breaks.Break
		want time.Duration
	}{
		"no flag":                {0, nil, HoldLimit},
		"a break":                {0, twin(0), HoldLimit},
		"a twin":                 {0, twin(2 * time.Second), HoldLimit},
		"a twin just below":      {0, twin(HoldLimit - 1), HoldLimit},
		"a delay at the limit":   {0, twin(HoldLimit), 2 * HoldLimit},
		"a twin and a set limit": {roomy, twin(2 * time.Second), roomy},
	} {
		if got := longestHold(c.set, c.flag); got != c.want {
			t.Errorf("%s: the limit is %v, want %v", name, got, c.want)
		}
	}
}

// A timer that runs on after its answer was taken back would end the program later, in the middle
// of a run. Stop says whether it was still running, so nothing here waits for it.
func TestAnAnswerTakenBackLeavesNoTimerRunning(t *testing.T) {
	came := time.Now()
	for name, takeBack := range map[string]func(*stream){
		"released": func(s *stream) { s.release(breaks.Out{At: came.Add(time.Millisecond), Pos: 1}) },
		"let go":   func(s *stream) { s.letGo(make(chan message, 1)) },
	} {
		p, _ := bare(t)
		p.limit = roomy
		s := &stream{proxy: p}
		s.keep(1, p.messages.received(1, responseSide, 1, came, nil))
		timer := s.kept[1].timer
		takeBack(s)
		if timer.Stop() {
			t.Errorf("%s: the timer was still running", name)
		}
	}
}
