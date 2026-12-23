package replay

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The tests here change one thing in a saved story, or in minus's log, and want the replay to say
// so. Without them a check could be lost and every other test would stay green.

// cut reads a saved story and keeps the states up to and including the step last.
func cut(t *testing.T, name string, last int) story {
	t.Helper()
	s, err := readStory(stories + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	s.States = s.States[:last+1]
	return s
}

func TestTheReplayCatchesAChangedStory(t *testing.T) {
	for _, c := range []struct {
		change      string
		story       string
		last        int
		edit        func([]state)
		late        time.Duration
		differs     bool
		wantMessage string
	}{
		{"an at is wrong", "intact-3.json", 19, func(s []state) { s[15].At["a"] = 0 },
			noFlag, true, "step 15 (receive): the client and the model differ: watch a is at"},
		{"a copy is wrong", "intact-3.json", 19, func(s []state) { s[15].Copy["a"] = 0 },
			noFlag, true, "step 15 (receive): the client and the model differ: watch a is at"},
		// Watch a does not get the last progress message, so it is left over when the story ends.
		// It carries the same revision as any progress message sent without a write before it.
		{"a message is left over", "intact-3.json", 19, func(s []state) {
			s[18].Ready, s[19].At["a"] = []string{"b"}, s[18].At["a"]
		}, noFlag, true, "after the last step: the client and the model differ: watch a: want progress"},
		// The story ends at the dropChange, before any later message makes the copy wrong.
		{"no copy is wrong at the end of a drop story", "drop-1.json", 12, func([]state) {},
			hide, true, "a drop story, but no copy is wrong at its end"},
		// The change is sent and then neither received nor left on the way, so that only minus's
		// log can tell that it was hidden.
		{"the flag did what no step says", "intact-3.json", 11, func(s []state) { s[11].Stream = nil },
			hide, false, "0 times, minus hid it 1 times"},
	} {
		t.Run(c.change, func(t *testing.T) {
			t.Parallel()
			s := cut(t, c.story, c.last)
			c.edit(s.States)
			err := replay(t, s, c.late)
			if err == nil || !strings.Contains(err.Error(), c.wantMessage) || errors.Is(err, errDiffers) != c.differs {
				t.Errorf("replay: %v, want %q", err, c.wantMessage)
			}
		})
	}
}

// The story is what watch.qnt's "unsynced" does, called intact: a progress message passes a change
// that was not sent yet. The client does what the model says, and its copy is wrong all the same.
func TestAnIntactStoryWithAWrongCopyIsCaught(t *testing.T) {
	s, err := readStory("testdata/unsynced-called-intact.json")
	if err != nil {
		t.Fatal(err)
	}
	err = replay(t, s, noFlag)
	if !errors.Is(err, errDiffers) || !strings.Contains(err.Error(), "step 5 (receive)") ||
		!strings.Contains(err.Error(), "intact, but the copies of [a] are wrong") {
		t.Errorf("replay: %v, want the wrong copy of a at step 5", err)
	}
}

// goodLog is what minus says about two watches on one stream and one answer it did something to.
func goodLog(target record.Event, did string) []logLine {
	first, second := int64(0), int64(1)
	return []logLine{
		{Kind: "open", Method: "/etcdserverpb.Watch/Watch", Stream: 1},
		{Kind: "message", Stream: 1, Watch: &first, Did: record.DidNothing},
		{Kind: "message", Stream: 1, Watch: &second, Did: did, EventsIn: record.Events{target}},
	}
}

func TestTheLogCheckRefuses(t *testing.T) {
	pl := plan{target: change{"a", 1}}
	target := (&player{plan: pl}).event(pl.target)
	for _, c := range []struct {
		change      string
		late        time.Duration
		did         string
		edit        func([]logLine) []logLine
		wantMessage string // "" means the log is accepted
	}{
		{"nothing, without a flag", noFlag, record.DidNothing, nil, ""},
		{"nothing, with the break", hide, record.DidHid, nil, ""},
		{"nothing, with the twin", twin, record.DidHeld, nil, ""},
		{"a flag that nobody gave", noFlag, record.DidHid, nil, "minus has no flag"},
		{"a break that did not fire", hide, record.DidNothing, nil, "minus hid it 0 times"},
		{"a hidden change that was sent", hide, record.DidHid, func(l []logLine) []logLine {
			l[2].EventsOut = record.Events{target}
			return l
		}, "minus hid it 0 times"},
		{"a twin that did not fire", twin, record.DidNothing, nil, "the twin should hold"},
		{"a twin that also hid", twin, record.DidHeld, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "message", Stream: 1, Did: record.DidHid})
		}, "the twin should hold"},
		{"one stream too many", noFlag, record.DidNothing, func(l []logLine) []logLine {
			return append(l, l[0])
		}, "2 Watch streams for 1 clients"},
		{"watches on two streams", noFlag, record.DidNothing, func(l []logLine) []logLine {
			l[2].Stream = 2
			return l
		}, "do not share a stream"},
	} {
		lines := goodLog(target, c.did)
		if c.edit != nil {
			lines = c.edit(slices.Clone(lines))
		}
		p := &player{plan: pl, clients: 1, drops: 1, minus: &proxy{stop: func() {}, read: lines}}
		err := p.checkLog(c.late, true)
		if (c.wantMessage == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.wantMessage)) {
			t.Errorf("%s: checkLog says %v, want %q", c.change, err, c.wantMessage)
		}
	}
}
