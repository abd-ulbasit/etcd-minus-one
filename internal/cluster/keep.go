package cluster

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// keepName is the Pod that is there before every row and is never touched.
const keepName = "keep"

// followKeep wants the container of keep that the node ran first to run in every later reading,
// and no new attempt of it. keep is our first request, so it does not run at once: it has to by
// the time the node counts.
func (r *run) followKeep() {
	sandbox := "" // of the container that ran first
	for _, rd := range r.rounds {
		if !rd.Node.OK {
			continue
		}
		running, again := keepOn(rd.Node.Items)
		t := rd.Node.Start
		switch {
		case again:
			r.addTrouble(t, "keep has a new attempt at %d", t)
		case sandbox != "" && !slices.Contains(running, sandbox):
			r.addTrouble(t, "keep stopped: the node does not run it at %d", t)
		case sandbox == "" && len(running) == 0 && r.nodeCounts(t):
			r.addTrouble(t, "keep did not run at %d", t)
		}
		if sandbox == "" && len(running) > 0 {
			sandbox = running[0]
		}
	}
}

// keepOn gives the sandboxes of keep that have a running container, and whether the node has a
// later attempt of one of its containers, running or ended.
func keepOn(node record.NodePods) (running []string, again bool) {
	for _, p := range node {
		if p.Name != keepName {
			continue
		}
		for _, c := range p.Containers {
			again = again || c.Attempt > 0
			if c.State == record.StateRunning {
				running = append(running, p.Sandbox)
			}
		}
	}
	return running, again
}
