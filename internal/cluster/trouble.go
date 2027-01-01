package cluster

import "fmt"

// trouble is something that happened to a program or to keep, and that we did not do. It spoils
// the step in which it happened and every later one: what those show is shown by a cluster that
// is not the one we started.
type trouble struct {
	step   int
	reason string
}

// addTrouble charges the step that was on at t. What happened before our first request is charged
// to the first step.
func (r *run) addTrouble(t int64, format string, about ...any) {
	reason := fmt.Sprintf(format, about...)
	r.troubles = append(r.troubles, trouble{max(r.stepOf(t), 0), reason})
}

// troubled gives the first trouble that spoils a step, or "".
func (r *run) troubled(step int) string {
	for _, t := range r.troubles {
		if t.step <= step {
			return t.reason
		}
	}
	return ""
}
