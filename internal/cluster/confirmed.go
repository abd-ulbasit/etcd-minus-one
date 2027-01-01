package cluster

import (
	"fmt"
	"maps"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// confirmed is question 1 for one step: every get and list asked in it. It also gives the time
// from which all were right, by whole rounds: a round with one wrong answer is a wrong round.
func (r *run) confirmed(step int) (questions.Result, int64) {
	result := yes()
	var began []int64 // when each round of the step was first asked
	lastWrong := int64(0)
	for _, round := range r.answers() {
		var asked []int64
		right := true
		for _, a := range round {
			if r.stepOf(a.start) != step {
				continue
			}
			asked = append(asked, a.start)
			judged := r.judgeAnswer(a)
			right = right && judged.Verdict == questions.Yes
			result = worse(result, judged)
		}
		if len(asked) == 0 {
			continue
		}
		first := slices.Min(asked)
		began = append(began, first)
		if !right {
			lastWrong = max(lastWrong, first)
		}
	}
	return result, firstAfter(began, lastWrong)
}

// worse keeps the first reason of the worst verdict: a "no" that was seen stays one, whatever
// else could not be judged.
func worse(so, next questions.Result) questions.Result {
	first := next.Verdict == questions.No && so.Verdict != questions.No
	if first || next.Verdict == questions.CannotJudge && so.Verdict == questions.Yes {
		return next
	}
	return so
}

// firstAfter is the earliest of the times that is later than t, or 0.
func firstAfter(times []int64, t int64) int64 {
	slices.Sort(times)
	for _, at := range times {
		if at > t {
			return at
		}
	}
	return 0
}

// judgeAnswer judges every object that an answer shows or should show.
func (r *run) judgeAnswer(a answer) questions.Result {
	shown := map[string]*record.Object{}
	for _, name := range r.asked(a) {
		shown[name] = nil
	}
	for _, o := range a.shows {
		shown[o.Name] = &o
	}
	result := yes()
	for _, name := range slices.Sorted(maps.Keys(shown)) {
		judged := r.judgeObject(id{a.resource, name}, a.start, a.end, shown[name])
		if judged.Verdict != questions.Yes {
			judged.Reason = fmt.Sprintf("a %s of %s at %d: %s", a.how, a.resource, a.start, judged.Reason)
		}
		result = worse(result, judged)
	}
	return result
}

// asked are the objects that an answer is about, also those it does not show: the one of a get,
// every Pod that was ever written for a list of the Pods, and the object of the row for the other
// list, which holds no other.
func (r *run) asked(a answer) []string {
	switch {
	case a.how == record.HowGet:
		return []string{a.name}
	case a.resource != record.ResourcePods:
		return []string{r.row.Object.Name}
	}
	var names []string
	for key := range r.history {
		if key.resource == record.ResourcePods {
			names = append(names, key.name)
		}
	}
	return names
}
