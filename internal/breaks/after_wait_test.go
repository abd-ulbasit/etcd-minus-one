package breaks

import (
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// waiting starts a Step and wants it to wait. The channel gives what it said.
func waiting(t *testing.T, s *Stream, in []byte) <-chan []Out {
	t.Helper()
	said := make(chan []Out, 1)
	go func() {
		out, err := s.Step(ms(1), in)
		if err != nil {
			t.Error(err)
		}
		said <- out
	}()
	select {
	case out := <-said:
		t.Fatalf("did not wait for etcd's answer to the create of the mark: %+v", out)
	case <-time.After(20 * time.Millisecond):
	}
	return said
}

// The target can be on a watch before etcd's answer to the create of the mark is at minus.
func TestAfterWaitsForTheAnswerWhileTheCreateIsOnItsWay(t *testing.T) {
	for name, c := range map[string]struct {
		revision int64
		answer   []byte
		hidden   bool
	}{
		"above the mark": {12, acceptedAt(t, markAt), true},
		"below the mark": {8, acceptedAt(t, markAt), false},
		"create refused": {12, refusedAt(t, markAt), false},
	} {
		t.Run(name, func(t *testing.T) {
			b := marked(record.FlagSkipChange, "UPDATE", 0)
			create := sendMark(t, b)
			passes(t, b.NewStream(), updated(keep, 12), created(ghost, 13)) // not the target: no wait
			in := encode(t, updated(ghost, c.revision))
			said := waiting(t, b.NewStream(), in)
			answers(t, create, t0, c.answer, nil)
			out := <-said
			if hidden := len(out) == 0; hidden != c.hidden {
				t.Errorf("hidden %v, want %v: %+v", hidden, c.hidden, out)
			}
		})
	}
}

func TestAfterGivesUpOnAnAnswerThatNeverComes(t *testing.T) {
	b := marked(record.FlagSkipChange, "UPDATE", 0)
	b.lost.limit = time.Millisecond
	sendMark(t, b)
	_, err := b.NewStream().Step(ms(1), encode(t, updated(ghost, 12)))
	if err == nil || !strings.Contains(err.Error(), mark) {
		t.Fatalf("got %v", err)
	}
}
