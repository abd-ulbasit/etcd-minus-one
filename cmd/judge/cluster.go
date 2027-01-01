package main

import (
	"strings"

	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runshape"
)

// A row of a cluster has its run B in a whole cluster. Its run A, made here, has the flags of that
// run B, so the traffic writes the keys that those flags name. No Kubernetes object is made up,
// because minus does not look into values. The values here are short marks.

// clusterPlan takes the row from the second table of internal/rows. What the traffic and the
// judge ask of a row of milestone 2, they can ask of it too.
func clusterPlan(number int) (plan, error) {
	row, err := rows.ClusterByNumber(number)
	if err != nil {
		return plan{}, err
	}
	p := plan{cluster: &row, row: rows.Row{Number: row.Number, Name: row.Name, Steps: row.Steps,
		BreakOutages: row.BreakOutages, TwinOutages: row.TwinOutages}}
	// The key that the part of the row is about. Row 7 has no target: it makes a Pod.
	_, p.key, _ = strings.Cut(row.Target, ":")
	if row.Target == "" {
		p.key, err = row.PodKey()
	}
	return p, err
}

// clusterParts are the parts of the rows of a cluster. Rows 4 and 7 take the steps of milestone
// 2, with the key of the plan. For row 7 that is the Pod that fired.CheckCluster looks for.
var clusterParts = map[int]func(*story){
	1: (*story).rollPod,
	4: func(s *story) { s.put(s.key, "made") },
	5: (*story).scaleAndRoll,
	7: func(s *story) { s.restore(s.key) },
}

// rollPod is row 1: a Pod that is updated twice before GO and three times after it. The first
// update after GO is the one that minus hides, and the two behind it must arrive.
func (s *story) rollPod() {
	s.put(s.key, "made")
	s.put(s.key, "ready")
	s.put(s.key, "running")
	s.put(s.marker, "go")
	s.put(s.key, "marked for deletion")
	s.put(s.key, "stopping")
	s.put(s.key, "stopped")
}

// scaleAndRoll is row 5: a Deployment that is updated once, and after GO by two clients at once.
func (s *story) scaleAndRoll() {
	s.put(s.key, "made")
	s.put(s.key, "ready")
	s.put(s.marker, "go")
	s.race(s.key)
}

// use tells the story which row it is of.
func (s *story) use(p plan) {
	s.row, s.key = p.row, p.key
	if p.cluster == nil {
		s.part = parts[p.row.Number]
	} else {
		s.part, s.marker = clusterParts[p.row.Number], p.cluster.After
	}
}

// shape refuses traffic that did not come out as the row needs.
func (p plan) shape(reports []report.ClientReport, stored []model.EtcdRequest) error {
	if p.cluster != nil {
		return runshape.CheckCluster(*p.cluster, p.variant, reports, stored)
	}
	return runshape.Check(p.row.Number, p.variant, reports, stored)
}
