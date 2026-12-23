package questions

import (
	"fmt"
	"maps"

	"github.com/abd-ulbasit/etcd-minus-one/internal/follow"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// agreement is question 2, asked in every quiet round. stalledAt is when the first change began
// that watch 1 never showed, or 0.
func (r *run) agreement(stalledAt int64) Result {
	excused := ""
	for _, rd := range r.rounds {
		if !r.quiet(rd) {
			continue
		}
		gets, list, err := r.shown(rd)
		if err != nil {
			return Result{CannotJudge, err.Error()}
		}
		if !maps.Equal(gets, list.answer) {
			return Result{No, fmt.Sprintf("in round %d get shows %v and list %v", rd.number, gets, list.answer)}
		}
		if maps.Equal(list.answer, list.copy) {
			continue
		}
		reason := fmt.Sprintf("in round %d list shows %v and the watch's copy %v", rd.number, list.answer, list.copy)
		// A watch that may have stalled has an old copy for that reason alone.
		if r.watchAt(rd) == 1 && stalledAt != 0 && rd.start >= stalledAt {
			excused = "the watch may have stalled: " + reason
			continue
		}
		return Result{No, reason}
	}
	if excused != "" {
		return Result{CannotJudge, excused}
	}
	return Result{Verdict: Yes}
}

// views is what the list and the watch's copy showed in one round.
type views struct{ answer, copy map[string]string }

// shown gives the three things a round compares, each as name to version.
func (r *run) shown(rd round) (gets map[string]string, list views, err error) {
	gets = map[string]string{}
	for _, a := range rd.answers {
		if a.How == record.HowList {
			list.answer = named(a.Objects)
		} else {
			maps.Copy(gets, named(a.Objects))
		}
	}
	list.copy, err = r.copyAt(r.watchAt(rd), rd.end)
	return gets, list, err
}

// copyAt is what a program that believes watch n holds at time t.
func (r *run) copyAt(n int, t int64) (map[string]string, error) {
	f := follow.New(r.opens[n].Objects, r.opens[n].Version)
	for _, line := range r.watches[n][1:] {
		if line.T > t || line.Type == record.TypeClosed || line.Type == record.TypeError {
			continue
		}
		if err := f.Apply(line); err != nil {
			return nil, fmt.Errorf("keeping the copy of watch %d: %w", n, err)
		}
	}
	copied := f.Copy()
	maps.DeleteFunc(copied, func(name, _ string) bool { return !ours(name) })
	return copied, nil
}

func named(objects record.Objects) map[string]string {
	versions := map[string]string{}
	for _, object := range objects {
		if ours(object.Name) {
			versions[object.Name] = object.Version
		}
	}
	return versions
}
