package replay

import (
	"fmt"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkLog reads what minus says it did. Without it a story could pass with a flag that never
// fired, or with two watches that never shared a stream.
func (p *player) checkLog(late time.Duration, bothOpened bool) error {
	if err := p.minus.finish(); err != nil {
		return err
	}
	streams, ids := 0, map[int]map[int64]bool{}
	did := map[string]int{}
	for _, l := range p.minus.read {
		if l.Kind == "open" && l.Method == "/etcdserverpb.Watch/Watch" {
			streams++
		}
		if l.Watch != nil && *l.Watch >= 0 {
			if ids[l.Stream] == nil {
				ids[l.Stream] = map[int64]bool{}
			}
			ids[l.Stream][*l.Watch] = true
		}
		if l.Kind == "message" && l.Did != record.DidNothing {
			did[l.Did]++
		}
	}
	shared := false
	for _, watches := range ids {
		shared = shared || len(watches) == len(keys)
	}
	if streams != p.clients || (bothOpened && !shared) {
		return fmt.Errorf("the watches do not share a stream: %d Watch streams for %d clients", streams, p.clients)
	}
	return p.checkFlag(late, did)
}

func (p *player) checkFlag(late time.Duration, did map[string]int) error {
	target := p.event(p.plan.target)
	switch {
	case p.plan.early && late == hide:
		return p.checkOvertook(did)
	case late < 0:
		if len(did) != 0 {
			return fmt.Errorf("minus has no flag, but its log says %v", did)
		}
	case late == 0:
		// One hidden answer for each dropChange step, each of them the dropped change and nothing else.
		hidden := 0
		for _, l := range p.minus.with(target) {
			if l.Did == record.DidHid && len(l.EventsIn) == 1 && len(l.EventsOut) == 0 && l.TOut == 0 {
				hidden++
			}
		}
		if hidden == 0 || hidden != p.drops || did[record.DidHid] != p.drops || len(did) != 1 {
			return fmt.Errorf("the story drops %+v %d times, minus hid it %d times and did %v", target, p.drops, hidden, did)
		}
	default:
		held := 0
		for _, l := range p.minus.with(target) {
			if l.Did == record.DidHeld {
				held++
			}
		}
		if held == 0 || did[record.DidHeld] != held || len(did) != 1 {
			return fmt.Errorf("the twin should hold %+v and do nothing else, minus did %v", target, did)
		}
	}
	return nil
}

// progressMetHeld says whether the first progress message reached minus before the held change
// left it. Both times are from minus's own clock.
func (p *player) progressMetHeld() (bool, error) {
	var left, came int64
	for _, l := range p.minus.with(p.event(p.plan.target)) {
		if l.Did == record.DidHeld && left == 0 {
			left = l.TOut
		}
	}
	for _, l := range p.minus.read {
		// etcd gives a progress message the watch ID -1.
		if l.Watch != nil && *l.Watch == -1 && came == 0 {
			came = l.TIn
		}
	}
	if left == 0 || came == 0 {
		return false, fmt.Errorf("minus's log has no held change (t_out %d) or no progress message (t_in %d)", left, came)
	}
	return came < left, nil
}
