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
	// For each watch, when the first write began that it may only be late with. Watch 2 opens
	// after the last write.
	stalled := [4]int64{1: stalledAt, 3: r.missedBySecond()}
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
		for _, c := range list.copies {
			if maps.Equal(list.answer, c.objects) {
				continue
			}
			reason := fmt.Sprintf("in round %d list shows %v and %s %v", rd.number, list.answer, whose(c.watch), c.objects)
			// A watch that may have stalled has an old copy for that reason alone.
			if stalled[c.watch] != 0 && rd.start >= stalled[c.watch] {
				excused = "the watch may have stalled: " + reason
				continue
			}
			return Result{No, reason}
		}
	}
	if excused != "" {
		return Result{CannotJudge, excused}
	}
	return Result{Verdict: Yes}
}

func whose(watch int) string {
	if watch == 3 {
		return "the second client's copy"
	}
	return "the watch's copy"
}

// views is what the list and the copies of the open watches showed in one round.
type views struct {
	answer map[string]string
	copies []copied
}

type copied struct {
	watch   int
	objects map[string]string
}

// shown gives the things a round compares, each as name to version.
func (r *run) shown(rd round) (gets map[string]string, list views, err error) {
	gets = map[string]string{}
	for _, a := range rd.answers {
		switch a.How {
		case record.HowList:
			list.answer = named(a.Objects)
		case record.HowGet:
			maps.Copy(gets, named(a.Objects))
		}
	}
	watches := []int{r.watchAt(rd)}
	// The second client's copy counts from its OPEN to the restart.
	if len(r.watches[3]) > 0 && watches[0] == 1 && rd.start >= r.opens[3].T {
		watches = append(watches, 3)
	}
	for _, n := range watches {
		objects, err := r.copyAt(n, rd.end)
		if err != nil {
			return nil, views{}, err
		}
		list.copies = append(list.copies, copied{n, objects})
	}
	return gets, list, nil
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
