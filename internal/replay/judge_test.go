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
		// Step 15 takes the first message on the way at step 14.
		{"a change is another one", "intact-3.json", 19, func(s []state) { s[14].Stream[0].revision = 2 },
			noFlag, true, "step 15 (receive): the client and the model differ: watch a: want {Type:"},
		{"a change is a created message", "intact-3.json", 19,
			func(s []state) { s[14].Stream[0] = message{tag: "Created", key: "a"} },
			noFlag, true, "step 15 (receive): the client and the model differ: watch a: want created"},
		{"an at is wrong in an overtake story", "overtake-1.json", 11, func(s []state) { s[11].At["a"] = 0 },
			hide, true, "step 11 (receive): the client and the model differ: watch a is at"},
		// The story ends at the dropChange, before any later message makes the copy wrong.
		{"no copy is wrong at the end of a drop story", "drop-1.json", 12, func([]state) {},
			hide, true, "the story of a break, but no copy is wrong at its end"},
		// The story ends once progress has gone ahead, before the client takes it.
		{"no copy is wrong at the end of an overtake story", "overtake-1.json", 10, func([]state) {},
			hide, true, "the story of a break, but no copy is wrong at its end"},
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
			if errors.Is(err, errTooSlow) {
				t.Skip("not tested:", err)
			}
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
		{"a break that also hid something else", hide, record.DidHid, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "message", Stream: 1, Did: record.DidHid})
		}, "and did map[hid:2]"},
		{"a break that also held something", hide, record.DidHid, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "message", Stream: 1, Did: record.DidHeld})
		}, "and did map[held:1 hid:1]"},
		{"a hidden answer with another change in it", hide, record.DidHid, func(l []logLine) []logLine {
			l[2].EventsIn = record.Events{target, target}
			return l
		}, "minus hid it 0 times"},
		{"a hidden change with a time it was sent", hide, record.DidHid, func(l []logLine) []logLine {
			l[2].TOut = 1
			return l
		}, "minus hid it 0 times"},
		// After a reconnect the change comes again, and by then it is due.
		{"a twin that sent the change again", twin, record.DidHeld, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "message", Stream: 1, Did: record.DidNothing, EventsIn: record.Events{target}})
		}, ""},
		{"a twin that hid instead", twin, record.DidHid, nil, "the twin should hold"},
		{"a twin that also held something else", twin, record.DidHeld, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "message", Stream: 1, Did: record.DidHeld})
		}, "the twin should hold"},
		{"a second Watch stream that is not one", noFlag, record.DidNothing, func(l []logLine) []logLine {
			return append(l, logLine{Kind: "open", Method: "/etcdserverpb.KV/Range", Stream: 2})
		}, ""},
		{"one watch and a progress message", noFlag, record.DidNothing, func(l []logLine) []logLine {
			all := int64(-1)
			l[2].Watch = &all
			return l
		}, "do not share a stream"},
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

// A story can drop its change more than once, and minus has to hide it every time.
func TestTheLogCheckCountsEveryDrop(t *testing.T) {
	pl := plan{target: change{"a", 1}}
	target := (&player{plan: pl}).event(pl.target)
	sentAllTheSame := logLine{Kind: "message", Stream: 1, Did: record.DidHid,
		EventsIn: record.Events{target}, EventsOut: record.Events{target}}
	lines := append(goodLog(target, record.DidHid), sentAllTheSame)
	p := &player{plan: pl, clients: 1, drops: 2, minus: &proxy{stop: func() {}, read: lines}}
	if err := p.checkLog(hide, true); err == nil || !strings.Contains(err.Error(), "minus hid it 1 times") {
		t.Errorf("checkLog of a drop that was sent: %v", err)
	}
	// A story that drops nothing cannot be a break, even if the flag did one thing.
	p = &player{plan: pl, clients: 1, minus: &proxy{stop: func() {}, read: goodLog(target, record.DidHeld)}}
	if err := p.checkLog(hide, true); err == nil || !strings.Contains(err.Error(), "minus hid it 0 times") {
		t.Errorf("checkLog of a break without a drop: %v", err)
	}
}

// A test that could not have failed must not pass as one that did.
func TestProgressMetHeld(t *testing.T) {
	pl := plan{target: change{"a", 1}}
	target := (&player{plan: pl}).event(pl.target)
	all := int64(-1)
	held := logLine{Did: record.DidHeld, TOut: 20, EventsIn: record.Events{target}}
	for _, c := range []struct {
		lines []logLine
		met   bool
		fails bool
	}{
		{[]logLine{held, {Watch: &all, TIn: 10}}, true, false},
		{[]logLine{held, {Watch: &all, TIn: 30}}, false, false},
		{[]logLine{held}, false, true},
		{[]logLine{{Watch: &all, TIn: 10}}, false, true},
	} {
		p := &player{plan: pl, minus: &proxy{read: c.lines}}
		if met, err := p.progressMetHeld(); met != c.met || (err != nil) != c.fails {
			t.Errorf("progressMetHeld of %+v: %v, %v", c.lines, met, err)
		}
	}
}
