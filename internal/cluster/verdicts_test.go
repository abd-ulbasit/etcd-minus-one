package cluster

import "github.com/abd-ulbasit/etcd-minus-one/internal/questions"

// runsVerdicts are the three answers to question 5.
func runsVerdicts(r Report) [steps]verdict {
	var all [steps]verdict
	for i, s := range r.Steps {
		all[i] = s.Runs.Verdict
	}
	return all
}

// agreesVerdicts are the three answers to question 6.
func agreesVerdicts(r Report) [steps]verdict {
	var all [steps]verdict
	for i, s := range r.Steps {
		all[i] = s.Agrees.Verdict
	}
	return all
}

// verdicts are the three answers to question 1.
func verdicts(r Report) [steps]verdict {
	var all [steps]verdict
	for i, s := range r.Steps {
		all[i] = s.Confirmed.Verdict
	}
	return all
}

type verdict = questions.Verdict

const (
	Y = questions.Yes
	N = questions.No
	C = questions.CannotJudge
)

// only is yes everywhere but in one step.
func only(step int, v verdict) [steps]verdict {
	all := [steps]verdict{Y, Y, Y}
	all[step] = v
	return all
}
