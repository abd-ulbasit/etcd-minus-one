package cluster

import (
	"fmt"
	"math/big"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Question 6, first part: get and list agree.

// instance is one object as one answer showed it. nil means that it did not show it.
type instance struct{ uid, version string }

// compared is what the gets of one kind in a round say beside the two lists around them.
type compared struct {
	asked  int64 // when the list before them was asked: the earliest of the three
	result questions.Result
}

// comparisons compares each get of a round with its two lists, for the Pods and for the object of
// the row. A kind of which a list was not answered has nothing to compare with.
func comparisons(rd record.Round) []compared {
	var all []compared
	if before, after := rd.Before.Pods, rd.After.Pods; before.OK && after.OK {
		result := getsAgree(rd, record.ResourcePods, podsByName(before.Items), podsByName(after.Items))
		all = append(all, compared{before.Start, result})
	}
	if before, after := rd.Before.Objects, rd.After.Objects; before.OK && after.OK {
		result := getsAgree(rd, before.Resource, objectsByName(before.Items), objectsByName(after.Items))
		all = append(all, compared{before.Start, result})
	}
	return all
}

func podsByName(items record.Pods) map[string]*instance {
	byName := map[string]*instance{}
	for _, p := range items {
		byName[p.Name] = &instance{p.UID, p.Version}
	}
	return byName
}

func objectsByName(items record.ClusterObjects) map[string]*instance {
	byName := map[string]*instance{}
	for _, o := range items {
		byName[o.Name] = &instance{o.UID, o.Version}
	}
	return byName
}

// getsAgree compares every answered get of one resource. The same object means the same resource,
// name and UID.
func getsAgree(rd record.Round, resource string, before, after map[string]*instance) questions.Result {
	result := yes()
	for _, g := range rd.Gets {
		if g.Resource != resource || !g.OK {
			continue
		}
		var got *instance
		switch {
		case g.Pod != nil:
			got = &instance{g.Pod.UID, g.Pod.Version}
		case g.Object != nil:
			got = &instance{g.Object.UID, g.Object.Version}
		}
		judged := between(before[g.Name], got, after[g.Name])
		if judged.Verdict != questions.Yes {
			judged.Reason = fmt.Sprintf("in the round at %d, %s %s: the list before shows %s, the get %s, the list after %s: %s",
				rd.Start, resource, g.Name, told(before[g.Name]), told(got), told(after[g.Name]), judged.Reason)
		}
		result = worse(result, judged)
	}
	return result
}

func told(i *instance) string {
	if i == nil {
		return "nothing"
	}
	return i.uid + " at " + i.version
}

// between says whether a get may show this between two lists. An object that both lists show must
// be there. Otherwise nothing is right, and so is what one of the lists shows: not older than in
// the list before, not newer than in the list after.
func between(before, got, after *instance) questions.Result {
	for _, i := range []*instance{before, got, after} {
		if i == nil {
			continue
		}
		if _, ok := numberOf(i.version); !ok {
			return cannot("a version is no number")
		}
	}
	both := before != nil && after != nil && before.uid == after.uid
	if got == nil {
		if both {
			return no("the get lacks it")
		}
		return yes()
	}
	notOlder := before != nil && got.uid == before.uid && compare(got, before) >= 0
	notNewer := after != nil && got.uid == after.uid && compare(got, after) <= 0
	if both && notOlder && notNewer || !both && (notOlder || notNewer) {
		return yes()
	}
	return no("the get does not fit the lists")
}

// compare compares two versions that are numbers, of any length.
func compare(a, b *instance) int {
	x, _ := new(big.Int).SetString(a.version, 10)
	y, _ := new(big.Int).SetString(b.version, 10)
	return x.Cmp(y)
}
