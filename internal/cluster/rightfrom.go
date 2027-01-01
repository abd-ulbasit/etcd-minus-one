package cluster

import "slices"

// rightFrom gives when the first round began from which on every answer in a step was right, or 0.
// wrong has, for each question, the rounds with an answer that is not, by their place in answers.
// A get, list or reading that failed early is no answer, so no wrong one: its round counts as right.
func (r *run) rightFrom(step int, wrong ...map[int]bool) int64 {
	var began []int64 // when each round of the step was first asked
	lastWrong := int64(0)
	for i, round := range r.answers() {
		var asked []int64
		for _, a := range round {
			if r.stepOf(a.start) == step {
				asked = append(asked, a.start)
			}
		}
		var from int64
		switch {
		case len(asked) > 0:
			from = slices.Min(asked)
			began = append(began, from)
		case i < len(r.rounds):
			// No get or list of this round was answered in the step. Its node was still read.
			from = r.rounds[i].Start
		}
		if slices.ContainsFunc(wrong, func(w map[int]bool) bool { return w[i] }) {
			lastWrong = max(lastWrong, from)
		}
	}
	return firstAfter(began, lastWrong)
}
