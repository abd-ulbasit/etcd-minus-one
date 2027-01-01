package cluster

import (
	"cmp"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A made up etcd that truly stops twice, as in row 7. It is copied in the first stop, from 10 to
// 15, and in the second, from 40 to 50, an older copy or the latest state is put back. With the older
// copy it forgets what was written in between and gives those numbers again. The model knows what
// every state includes, so it knows the right answer without using the times and numbers as the
// judge does.

var stopTimes = [][2]float64{{10, 15}, {40, 50}}

// made up write. sees are the writes that the state after it includes, itself too.
type truthWrite struct {
	key                      id
	asked, effect, confirmed float64
	number                   int
	gone                     bool
	mark                     string
	marks                    []string
	sees                     map[int]bool
}

// atAStop says that a write overlaps a stop, so that the judge may not know on which side it was.
func (w truthWrite) atAStop(stop [2]float64) bool {
	return w.confirmed >= stop[0] && w.asked <= stop[1]
}

// span is a write's times: asked somewhere in a stretch that no stop reaches.
func span(r *rand.Rand, from, to float64) truthWrite {
	asked := from + r.Float64()*(to-from)
	effect := asked + r.Float64()
	return truthWrite{asked: asked, effect: effect, confirmed: effect + r.Float64()}
}

// atStop is a write under way at the beginning or the end of a stop. etcd takes it before it has
// really stopped or once it is back, never in between.
func atStop(r *rand.Rand, stop [2]float64) truthWrite {
	if r.IntN(2) == 0 {
		effect := stop[0] + 0.4*r.Float64()
		return truthWrite{asked: effect - r.Float64(), effect: effect, confirmed: stop[0] + 0.5 + r.Float64()}
	}
	effect := stop[1] - 0.4*r.Float64()
	return truthWrite{asked: stop[1] - 0.5 - r.Float64(), effect: effect, confirmed: effect + r.Float64()}
}

// made up writes, in the order in which etcd took them. count and keep are there from the start,
// ghost is made between the stops, and web-0, which is not ours, is also removed and made again.
func truthWrites(r *rand.Rand, atStops bool) []truthWrite {
	var writes []truthWrite
	add := func(w truthWrite, resource, name string) {
		w.key = id{resource, name}
		writes = append(writes, w)
	}
	objects := []id{{cms, "count"}, {pods, "keep"}, {pods, "ghost"}, {pods, "web-0"}}
	for _, o := range objects {
		if o.name != "ghost" {
			add(span(r, 1, 1.5), o.resource, o.name)
		}
		for _, stretch := range [][2]float64{{4, 7}, {17, 36}, {52, 80}} {
			if o.name == "ghost" && stretch[0] < 10 {
				continue
			}
			for range r.IntN(4) {
				add(span(r, stretch[0], stretch[1]), o.resource, o.name)
			}
		}
		if atStops && r.IntN(3) == 0 {
			add(atStop(r, stopTimes[r.IntN(2)]), o.resource, o.name)
		}
	}
	slices.SortFunc(writes, func(a, b truthWrite) int { return cmp.Compare(a.effect, b.effect) })
	return writes
}

// apply lets etcd take the writes in order: it says what each one does, which number it gets and
// what the state after it includes. old says that the second stop puts the older copy back.
func apply(r *rand.Rand, writes []truthWrite, old bool) {
	type state struct {
		there bool
		marks []string
		sees  map[int]bool
	}
	now, copied := map[id]state{}, map[id]state{}
	number, copiedNumber, marks, stops := 0, 0, 0, 0
	for i := range writes {
		w := &writes[i]
		for ; stops < 2 && w.effect > (stopTimes[stops][0]+stopTimes[stops][1])/2; stops++ {
			if stops == 0 {
				copied, copiedNumber = maps.Clone(now), number
			} else if old {
				now, number = maps.Clone(copied), copiedNumber
			}
		}
		s := now[w.key]
		w.gone = w.key.name == "web-0" && s.there && r.IntN(3) == 0
		if w.key.name != "web-0" {
			marks++
			w.mark = "m" + strconv.Itoa(marks)
		}
		number++
		w.number = number
		w.sees = maps.Clone(s.sees)
		if w.sees == nil {
			w.sees = map[int]bool{}
		}
		w.sees[i] = true
		if w.mark != "" {
			w.marks = append(slices.Clone(s.marks), w.mark)
			slices.Sort(w.marks)
		}
		now[w.key] = state{there: !w.gone, marks: w.marks, sees: w.sees}
	}
}

// truth is what can be said about an answer, asked at start and here at end, that shows the state
// after the write shown with these marks, or nothing when shown is -1. known says that the times
// of the writes leave no doubt on which side of each stop they were.
func truth(writes []truthWrite, key id, start, end float64, shown int, marks []string, old bool) (want verdict, known bool) {
	var before []int // the writes of the object that were confirmed before the question
	known = true
	for i, w := range writes {
		if w.key != key {
			continue
		}
		if w.confirmed < start {
			before = append(before, i)
		}
		for _, stop := range stopTimes {
			if old && end >= stop[0] && w.atAStop(stop) {
				known = false
			}
		}
	}
	if shown < 0 {
		// A removal erases all before it: not there is right if one came after all that was confirmed.
		erased := slices.ContainsFunc(writes, func(w truthWrite) bool {
			return w.key == key && w.gone && w.asked < end &&
				!slices.ContainsFunc(before, func(i int) bool { return writes[i].effect > w.effect })
		})
		if len(before) > 0 && !erased {
			return N, known
		}
		return Y, known
	}
	for _, w := range writes {
		if w.key != key || w.mark == "" {
			continue
		}
		has := slices.Contains(marks, w.mark)
		if !has && w.confirmed < start || has && w.asked >= end {
			return N, known
		}
	}
	return truthOfNumber(writes, key, end, writes[shown].number, before), known
}

// truthOfNumber judges the number: any write of the object that had it and had begun may be the
// one that is shown. It is right if it includes all that was confirmed before the question.
func truthOfNumber(writes []truthWrite, key id, end float64, number int, before []int) verdict {
	begun, right := 0, 0
	for _, w := range writes {
		if w.key != key || w.number != number || w.gone || w.asked >= end {
			continue
		}
		begun++
		if !slices.ContainsFunc(before, func(i int) bool { return !w.sees[i] }) {
			right++
		}
	}
	switch {
	case begun > 0 && right == begun:
		return Y
	case right == 0:
		return N
	}
	return C
}

// judgeOf gives the judge what it would read of these writes.
func judgeOf(t *testing.T, writes []truthWrite, old bool) *run {
	t.Helper()
	what := record.WhatPutBackNow
	if old {
		what = record.WhatPutBackOld
	}
	r := &run{history: map[id][]written{}, ours: map[id][]record.Write{}, outages: []record.Outage{
		{What: record.WhatCopy, Start: at(10), Ready: at(15)}, {What: what, Start: at(40), Ready: at(50)}}}
	var list []Write
	for _, w := range writes {
		version := strconv.Itoa(w.number)
		list = append(list, Write{w.key.resource, w.key.name, version, at(w.asked), at(w.confirmed), w.gone})
		if w.mark != "" {
			r.ours[w.key] = append(r.ours[w.key], record.Write{Start: at(w.asked), End: at(w.confirmed),
				Op: record.OpUpdate, Name: w.key.name, Mark: w.mark, Version: version})
		}
	}
	if err := r.addWrites(list); err != nil {
		t.Fatal(err)
	}
	return r
}

// ask makes up an answer: a time, and the state after any write of the object, early or late, or
// nothing. Now and then a mark is left out.
func ask(r *rand.Rand, writes []truthWrite) (key id, start, end float64, shown int, object *record.Object) {
	pick := r.IntN(len(writes))
	key = writes[pick].key
	// Half of the time soon after the write, where the answers are close.
	start = 2 + r.Float64()*85
	if r.IntN(2) == 0 {
		start = max(2, writes[pick].confirmed+20*r.Float64()-2)
	}
	// And when a number comes twice, around the time the second is written: few answers fall there
	// by chance.
	for _, w := range writes {
		if w.key == key && w.number == writes[pick].number && w.asked > writes[pick].confirmed && r.IntN(2) == 0 {
			start = w.asked + r.Float64() - 0.5
		}
	}
	end = start + 2*r.Float64()
	if writes[pick].gone || r.IntN(6) == 0 {
		return key, start, end, -1, nil
	}
	marks := append([]string{}, writes[pick].marks...)
	if len(marks) > 0 && r.IntN(8) == 0 {
		marks = slices.Delete(marks, 0, 1)
	}
	return key, start, end, pick, &record.Object{Name: key.name, Version: strconv.Itoa(writes[pick].number), Marks: marks}
}

// TestAgainstTheTruth compares the judge with the model, answer by answer, yes and no alike.
func TestAgainstTheTruth(t *testing.T) {
	const runs, answers, first = 300, 200, 20270102
	t.Logf("seeds %d to %d", first, first+runs-1)
	seen := map[bool]map[verdict]int{false: {}, true: {}}
	for seed := range uint64(runs) {
		r := rand.New(rand.NewPCG(first+seed, 0))
		old, atStops := seed%4 != 0, seed%3 == 0
		writes := truthWrites(r, atStops)
		apply(r, writes, old)
		judge := judgeOf(t, writes, old)
		for range answers {
			key, start, end, shown, object := ask(r, writes)
			var marks []string
			if object != nil {
				marks = object.Marks
			}
			want, known := truth(writes, key, start, end, shown, marks, old)
			got := judge.judgeObject(key, at(start), at(end), object)
			seen[known][got.Verdict]++
			// With a write at a stop the judge says nothing, but for a "no" that holds either way.
			wrong := known && got.Verdict != want || !known && got.Verdict == Y
			if wrong {
				t.Fatalf("seed %d: %s from %v to %v shows %+v: got %+v, want %v (known %v)\n%+v",
					first+seed, key.name, start, end, object, got, want, known, writes)
			}
		}
	}
	t.Logf("verdicts: %v", seen)
	for _, v := range []verdict{Y, N, C} {
		if seen[true][v] < 100 {
			t.Errorf("the model made only %d answers that are %v", seen[true][v], v)
		}
	}
}
