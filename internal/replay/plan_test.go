package replay

import "fmt"

// change names one write of a story: the key and the model's revision.
type change struct {
	key      string
	revision int
}

// plan is what has to be known before the first step.
type plan struct {
	// target is the one write that is a DELETE, the one minus is told about: the dropped change,
	// or in an intact story the first one sent.
	target change
	drops  int // dropChange steps
}

// planOf refuses a story that our flag cannot play. Leaving such a step out would hide a gap.
func planOf(s story) (plan, error) {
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
