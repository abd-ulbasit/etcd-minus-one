package replay

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// What is different about an "overtake" story: the flag is -early-progress, which holds one create
// for two seconds and lets progress messages pass it.

// errTooSlow is for a story that was not played: a progress message that had to pass the held change
// reached minus two seconds or more after it. A pause of the machine does that, and a fault that
// keeps minus from reading would look the same here. So a skip says nothing about the code either way.
var errTooSlow = errors.New("progress reached minus two seconds late, and the held change had left")

// overtakes says whether a sendProgress in this state goes ahead of a change in the model.
func overtakes(before state) bool {
	return slices.ContainsFunc(before.Stream, func(m message) bool { return m.tag == "Change" })
}

// planOvertake finds the held change, the first one overtaken. It refuses the stories in which the
// flag could not hold that change at all. specs/stories.sh refuses more, and specs/README.md says which
// of those the flag could play all the same.
func planOvertake(s story) (plan, error) {
	p := plan{early: true}
	for i := 1; i < len(s.States); i++ {
		before := s.States[i-1]
		if s.States[i].Action != "sendProgress" || !overtakes(before) {
			continue
		}
		at := slices.IndexFunc(before.Stream, func(m message) bool { return m.tag == "Change" })
		first := change{before.Stream[at].key, before.Stream[at].revision}
		if p.target == (change{}) {
			p.target = first
		}
		if first != p.target {
			return p, fmt.Errorf("planning %s: step %d overtakes %v first, our flag holds %v", s.name, i, first, p.target)
		}
	}
	if p.target == (change{}) {
		return p, fmt.Errorf("planning %s: progress never overtakes a change", s.name)
	}
	log := s.States[len(s.States)-1].Log
	if slices.Index(log, p.target.key)+1 != p.target.revision {
		return p, fmt.Errorf("planning %s: %v is not the key's first write, our flag holds a create", s.name, p.target)
	}
	return p, nil
}

// isProgress says that a line is about a progress message: etcd gives those the watch ID -1.
func isProgress(l logLine) bool { return l.Watch != nil && *l.Watch == -1 }

// passed waits until minus has logged the progress message just sent, so that nothing the story
// does next can get between the two. A message that had to overtake and did not is judged here, at
// once: it waited the two seconds out, so every later one would look like a pause of the machine.
func (p *player) passed(overtaking bool) error {
	if overtaking {
		p.moments++
	}
	lines, err := p.minus.awaitLines(p.progresses, isProgress)
	if err != nil {
		return fmt.Errorf("waiting for progress message %d in minus's log: %w", p.progresses, err)
	}
	came := lines[p.progresses-1]
	if !overtaking || came.Did == record.DidOvertook {
		return nil
	}
	if p.ranOut(came) {
		return errTooSlow
	}
	return fmt.Errorf("%w: progress message %d did not pass the held change, and two seconds had not run out",
		errDiffers, p.progresses)
}

// ranOut says whether two seconds lay between the arrival of the held change and of this message,
// both by minus's own clock. If they did not, it is the flag that is wrong. If they did, this clock
// cannot tell a paused machine from a minus that was slow to read.
func (p *player) ranOut(came logLine) bool {
	held := p.minus.with(p.event(p.plan.target))
	return len(held) > 0 && came.TIn-held[0].TIn >= twin.Microseconds()
}

// checkOvertook wants one "overtook" line for every progress message that went ahead of a change,
// the held change and nothing else marked as held, and no other mark. After a reconnect the change
// can be held again, so there can be more than one such line.
func (p *player) checkOvertook(did map[string]int) error {
	target := p.event(p.plan.target)
	held := 0
	for _, l := range p.minus.with(target) {
		if l.Did == record.DidHeld && len(l.EventsIn) == 1 {
			held++
		}
	}
	want := map[string]int{record.DidHeld: held, record.DidOvertook: p.moments}
	if held == 0 || p.moments == 0 || !maps.Equal(did, want) {
		return fmt.Errorf("progress should overtake %+v %d times, minus held it %d times and did %v",
			target, p.moments, held, did)
	}
	return nil
}
