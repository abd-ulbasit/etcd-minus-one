package cluster

import "github.com/abd-ulbasit/etcd-minus-one/internal/questions"

// getAndList is question 6 for one step, and the rounds with an answer that is not right. Get and list
// count from 30 seconds after our last request, but every round is looked at for the time from
// which all were right.
func (r *run) getAndList(step int) (questions.Result, map[int]bool) {
	result, wrong := yes(), map[int]bool{}
	for i, rd := range r.rounds {
		for _, c := range comparisons(rd) {
			if r.stepOf(c.asked) != step {
				continue
			}
			if c.result.Verdict != questions.Yes {
				wrong[i] = true
			}
			if r.listsCount(c.asked) {
				result = worse(result, c.result)
			}
		}
	}
	return worse(result, r.nodeAndLists(step, wrong)), wrong
}
