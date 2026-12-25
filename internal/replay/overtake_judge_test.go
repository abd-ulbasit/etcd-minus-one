package replay

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The tests here make each check of the overtake replay fail once.

// sends is a progress message of the model that goes out while these changes are on the way.
func sends(log []string, changes ...change) []state {
	before := state{Action: "receive"}
	for _, c := range changes {
		before.Stream = append(before.Stream, message{tag: "Change", key: c.key, revision: c.revision})
	}
	return []state{before, {Action: "sendProgress", Log: log}}
}

func TestRefusesAnOvertakeStoryOurFlagCannotPlay(t *testing.T) {
	log := []string{"a", "b", "a"}
	a, b := change{"a", 1}, change{"b", 2}
	for want, steps := range map[string][]state{
		"never overtakes a change":   sends(log),
		"is not the key's first":     sends(log, change{"a", 3}),
		"overtakes {b 2} first, our": append(sends(log, a, b), sends(log, b)...),
	} {
		_, err := planOf(story{Main: "overtake", States: append([]state{{Action: "init"}}, steps...)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("planOf: %v, want %q", err, want)
		}
	}
}

func TestTheOvertakeLogCheckRefuses(t *testing.T) {
	pl := plan{target: change{"a", 1}, early: true}
	target := (&player{plan: pl}).event(pl.target)
	held := logLine{Did: record.DidHeld, EventsIn: record.Events{target}}
	passed := logLine{Did: record.DidOvertook}
	for _, c := range []struct {
		change string
		lines  []logLine
		good   bool
	}{
		{"nothing", []logLine{held, passed}, true},
		{"the change held again after a reconnect", []logLine{held, held, passed}, true},
		{"nothing overtook", []logLine{held, {}}, false},
		{"one overtook too many", []logLine{held, passed, passed}, false},
		{"the change was not held", []logLine{passed, {EventsIn: record.Events{target}}}, false},
		{"something else was held too", []logLine{held, passed, {Did: record.DidHeld}}, false},
		{"a held answer with a second change", []logLine{
			{Did: record.DidHeld, EventsIn: record.Events{target, target}}, held, passed}, false},
		{"something was hidden", []logLine{held, passed, {Did: record.DidHid}}, false},
	} {
		lines := []logLine{{Kind: "open", Method: "/etcdserverpb.Watch/Watch", Stream: 1}}
		for _, l := range c.lines {
			l.Kind, l.Stream = "message", 1
			lines = append(lines, l)
		}
		p := &player{plan: pl, clients: 1, moments: 1, minus: &proxy{stop: func() {}, read: lines}}
		err := p.checkLog(hide, false)
		if c.good != (err == nil) || (err != nil && !strings.Contains(err.Error(), "progress should overtake")) {
			t.Errorf("%s: checkLog says %v, want good=%v", c.change, err, c.good)
		}
	}
}

// The model puts the second progress message ahead of the first, which has already left minus.
// specs/stories.sh has no rule for this, so the replay has to say it. The story is written by hand,
// by the rules of watch.qnt, and is not the model checker's.
func TestProgressCannotPassAnEarlierProgress(t *testing.T) {
	t.Parallel()
	s, err := readStory("testdata/progress-passes-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	err = replay(t, s, hide)
	if errors.Is(err, errTooSlow) {
		t.Skip("not tested:", err)
	}
	if !errors.Is(err, errDiffers) || !strings.Contains(err.Error(), "step 8 (receive)") {
		t.Errorf("replay: %v, want the client and the model to differ at step 8", err)
	}
}

// A story is only left out if minus's clock shows that the two seconds really ran out. A flag that
// does not hold, or holds progress too, is wrong, and passed says so at once.
func TestOnlyAPauseLeavesAStoryOut(t *testing.T) {
	pl := plan{target: change{"a", 1}, early: true}
	target := (&player{plan: pl}).event(pl.target)
	all := int64(-1)
	held := logLine{TIn: 100, EventsIn: record.Events{target}}
	late := 100 + twin.Microseconds()
	// A reconnect brings the change a second time. The two seconds count from the first.
	again := logLine{TIn: late - 1, EventsIn: record.Events{target}}
	for _, c := range []struct {
		change     string
		lines      []logLine
		overtaking bool
		want       error
	}{
		{"it overtook", []logLine{held, {Watch: &all, TIn: late, Did: record.DidOvertook}}, true, nil},
		{"it did not, and in time", []logLine{held, {Watch: &all, TIn: late - 1}}, true, errDiffers},
		{"it did not, and too late", []logLine{held, {Watch: &all, TIn: late}}, true, errTooSlow},
		{"too late, the change came twice", []logLine{held, again, {Watch: &all, TIn: late}}, true, errTooSlow},
		{"it had nothing to pass", []logLine{held, {Watch: &all, TIn: late}}, false, nil},
		{"the change was never seen", []logLine{{Watch: &all, TIn: late}}, true, errDiffers},
	} {
		p := &player{plan: pl, progresses: 1, minus: &proxy{read: slices.Clone(c.lines)}}
		if err := p.passed(c.overtaking); !errors.Is(err, c.want) {
			t.Errorf("%s: passed says %v, want %v", c.change, err, c.want)
		}
	}
}

// overtake-30 overtakes twice. A break that does not let progress pass must fail at the first: by
// the second, the two seconds that it made progress wait are over, and would pass for a pause. The
// twin's flag, treated as the break, is such a break.
func TestABreakThatHoldsProgressBackIsNotAPause(t *testing.T) {
	t.Parallel()
	s, err := readStory(stories + "/overtake-30.json")
	if err != nil {
		t.Fatal(err)
	}
	pl, err := planOf(s)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newPlayer(t, pl, twin)
	if err != nil {
		t.Fatal(err)
	}
	p.broken = true
	err = p.play(s, hide)
	if errors.Is(err, errTooSlow) && p.moments == 1 {
		t.Skip("not tested:", err)
	}
	if !errors.Is(err, errDiffers) || p.moments != 1 {
		t.Errorf("replay: %v after %d moments, want the client and the model to differ at the first", err, p.moments)
	}
}
