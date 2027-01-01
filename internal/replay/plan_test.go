package replay

import (
	"fmt"
	"maps"
	"slices"
)

// change names one write of a story: the key and the model's revision.
type change struct {
	key      string
	revision int
}

// plan is what has to be known before the first step.
type plan struct {
	// target is the one change minus is told about: the dropped one, in an intact story the first
	// one sent, and in an overtake story the one that is held.
	target change
	drops  int  // dropChange steps
	early  bool // the flag is -early-progress. The target is a create, otherwise it is a DELETE.
}

// planOf refuses a story that our flag cannot play. Leaving such a step out would hide a gap.
func planOf(s story) (plan, error) {
	if s.Main == "overtake" {
		return planOvertake(s)
	}
	var p plan
	dropped, sent := map[change]bool{}, map[change]bool{}
	var first change
	for _, st := range s.States[1:] {
		c := change{st.K, st.Sent[st.K]}
		switch st.Action {
		case "dropChange":
			p.target, dropped[c] = c, true
			p.drops++
		case "sendChange":
			sent[c] = true
			if first == (change{}) {
				first = c
			}
		}
	}
	switch {
	case len(dropped) > 1:
		return p, fmt.Errorf("planning %s: it drops %d changes, our flag hides one", s.name, len(dropped))
	case sent[p.target]:
		return p, fmt.Errorf("planning %s: it sends the dropped change %v, our flag cannot", s.name, p.target)
	case (s.Main == "drop") != (p.drops > 0):
		return p, fmt.Errorf("planning %s: a %q story with %d dropChange steps", s.name, s.Main, p.drops)
	}
	if s.Main == "intact" {
		p.target = first
	}
	if p.target == (change{}) {
		return p, fmt.Errorf("planning %s: it sends no change, so the twin has nothing to hold", s.name)
	}
	return p, nil
}

// follows refuses states that do not fit their actions in the log and in sent. The replay takes a
// story's writes and sends from its actions alone, so a story that lost a line, or has a wrong
// "sent", could be played as another story and still agree.
func follows(states []state) error {
	for i := 1; i < len(states); i++ {
		before, after := states[i-1], states[i]
		log := before.Log
		if after.Action == "write" {
			log = append(slices.Clone(log), after.K)
		}
		if !slices.Equal(after.Log, log) {
			return fmt.Errorf("step %d (%s): the log is %v, want %v", i, after.Action, after.Log, log)
		}
		sent, err := sentAfter(before, after)
		if err != nil {
			return fmt.Errorf("step %d (%s): %w", i, after.Action, err)
		}
		if !maps.Equal(after.Sent, sent) {
			return fmt.Errorf("step %d (%s): sent is %v, want %v", i, after.Action, after.Sent, sent)
		}
	}
	return nil
}

// sentAfter is what watch.qnt's action leaves in "sent": up to where each watch has been dealt with.
func sentAfter(before, after state) (map[string]int, error) {
	sent := maps.Clone(before.Sent)
	switch after.Action {
	case "openWatch":
		sent[after.K] = int(after.R)
	case "sendChange", "dropChange":
		// The first write of this key that the watch has not been dealt with yet.
		for i, key := range before.Log {
			if key == after.K && i+1 > sent[key] {
				sent[key] = i + 1
				return sent, nil
			}
		}
		return nil, fmt.Errorf("the watch %q is owed nothing", after.K)
	case "reconnect":
		for _, key := range before.Open {
			sent[key] = before.At[key]
		}
	}
	return sent, nil
}
