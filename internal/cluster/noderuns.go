package cluster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Question 5: the node runs what was asked for.

// nodeRuns is question 5 for one step, and the rounds in which the node was not as asked. One wrong
// round that counts is a "no". One that is too early to count still puts off the time from which
// all was right.
func (r *run) nodeRuns(step int) (questions.Result, map[int]bool) {
	result, wrong := yes(), map[int]bool{}
	for i, rd := range r.rounds {
		if !rd.Node.OK || r.stepOf(rd.Node.Start) != step {
			continue
		}
		reason := r.wrongNode(rd.Node)
		if reason == "" {
			continue
		}
		wrong[i] = true
		if r.counts(rd, step) {
			result = worse(result, no(reason))
		}
	}
	return result, wrong
}

// wrongNode says how the running containers differ, by the name and mark of their Pods, from
// those the row asks for, or "".
func (r *run) wrongNode(node record.NodeReading) string {
	var running []rows.ClusterPod
	for _, p := range node.Items {
		for _, c := range p.Containers {
			if c.State == record.StateRunning {
				running = append(running, rows.ClusterPod{Name: p.Name, Mark: p.Mark})
			}
		}
	}
	if asAsked(r.row.Pods, running) {
		return ""
	}
	return fmt.Sprintf("at %d the node runs %s, and asked for are %s", node.Start, listed(running), listed(r.row.Pods))
}

// asAsked says whether each running container is one that was asked for, and none of those is
// missing. Where a row has no name, Kubernetes makes one up, and each Pod still has its own.
func asAsked(asked, running []rows.ClusterPod) bool {
	left := slices.Clone(asked)
	seen := map[string]bool{}
	for _, p := range running {
		i := slices.Index(left, p)
		if i < 0 {
			i = slices.Index(left, rows.ClusterPod{Mark: p.Mark})
		}
		if i < 0 || seen[p.Name] {
			return false
		}
		seen[p.Name] = true
		left = slices.Delete(left, i, i+1)
	}
	return len(left) == 0
}

func listed(all []rows.ClusterPod) string {
	var each []string
	for _, p := range all {
		name := p.Name
		if name == "" {
			name = "a Pod"
		}
		each = append(each, name+" "+p.Mark)
	}
	return strings.Join(each, ", ")
}
