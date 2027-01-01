package cluster

import (
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The good runs of the four rows. keep is a Pod that nobody touches.

func keep() change { return ours(pods, "keep", "w1", 1) }

func row1() script {
	return script{number: 1, changes: []change{keep(),
		ours(sets, "web", "w1", 3), theirs(pods, "web-0", 3.3), theirs(pods, "web-0", 3.6),
		ours(cms, "go", "w1", 4), ours(sets, "web", "w2", 5), theirs(sets, "web", 5.3),
		// The Pod is marked for deletion, removed and made again.
		theirs(pods, "web-0", 8), removal(pods, "web-0", 9), theirs(pods, "web-0", 10), theirs(pods, "web-0", 11),
		theirs(sets, "web", 13)}}
}

func row4() script {
	return script{number: 4, changes: []change{keep(),
		ours(cms, "ghost", "w1", 3), ours(pods, "reader", "w1", 5), theirs(pods, "reader", 8)}}
}

func row5() script {
	return script{number: 5, changes: []change{keep(),
		ours(deps, "web", "w1", 3), theirs(pods, "web-a", 3.3), ours(cms, "go", "w1", 4),
		ours(deps, "web", "w2", 5), ours(deps, "web", "w3", 5.5), theirs(pods, "web-b", 8), theirs(pods, "web-c", 9),
		removal(pods, "web-a", 10), theirs(deps, "web", 11)}}
}

// row7 is row 7 as a store would show it that forgot nothing: the break, in which every answer is
// right all the same.
func row7() script {
	changes := []change{keep(), ours(cms, "count", "w1", 3)}
	for i, mark := range []string{"w2", "w3", "w4", "w5", "w6"} {
		changes = append(changes, ours(cms, "count", mark, 20+float64(i)))
	}
	changes = append(changes, ours(pods, "ghost", "w1", 26), theirs(pods, "ghost", 28))
	return script{number: 7, changes: changes, outages: []record.Outage{
		{What: record.WhatCopy, Start: at(10), Ready: at(15)},
		{What: record.WhatPutBackOld, Start: at(40), Ready: at(50)}}}
}

// row7Twin puts back a copy that lacks nothing.
func row7Twin() script {
	s := row7()
	s.outages[1].What = record.WhatPutBackNow
	return s
}

func all() map[string]func() script {
	clean := func() script {
		s := row7()
		s.outages = nil
		return s
	}
	return map[string]func() script{"row 1": row1, "row 4": row4, "row 5": row5,
		"row 7 break": row7, "row 7 twin": row7Twin, "row 7 clean": clean}
}

func TestGoodRuns(t *testing.T) {
	for name, s := range all() {
		t.Run(name, func(t *testing.T) {
			report := build(t, s()).judge()
			all := only(0, Y)
			if verdicts(report) != all || runsVerdicts(report) != all || agreesVerdicts(report) != all {
				t.Fatalf("got %+v", report.Steps)
			}
			// In step 1 the node runs what was asked for once the row has made its last Pod.
			first := map[string]float64{"row 1": 7, "row 4": 7, "row 5": 12}[name]
			if first == 0 {
				first = 27 // row 7 makes ghost late
			}
			want := []int64{at(first), at(462), at(802)}
			for i, step := range report.Steps {
				if step.RightFrom != want[i] || step.Confirmed.Reason != "" || step.Runs.Reason != "" || step.Agrees.Reason != "" || len(step.Restarts) != 0 {
					t.Errorf("step %d: %+v, want right from %d and no reason", i+1, step, want[i])
				}
			}
		})
	}
}

// The order of the lines of one kind is all that a file gives: the requests need not be sorted.
func TestRequestsInAnyOrder(t *testing.T) {
	m := build(t, row1())
	slices.Reverse(m.requests)
	if got := verdicts(m.judge()); got != only(0, Y) {
		t.Fatal(got)
	}
}
