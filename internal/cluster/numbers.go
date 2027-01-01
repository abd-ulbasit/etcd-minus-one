package cluster

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// numbers are those of the StatefulSet or Deployment at the end of a step: what the last get of
// it that was answered showed. They are nil for a ConfigMap, and when it was not there. They
// decide nothing.
func (r *run) numbers(step int) *record.Rollout {
	var last *record.Rollout
	for _, rd := range r.rounds {
		for _, g := range rd.Gets {
			if g.Resource != r.row.Object.Resource || !g.OK || r.stepOf(g.Start) != step {
				continue
			}
			last = nil
			if g.Object != nil {
				last = g.Object.Rollout
			}
		}
	}
	return last
}
