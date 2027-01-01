package cluster

import (
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The node of a made up run runs a container of each Pod that the store holds, and its programs
// restart only when we restart them.

// uid tells a Pod from an earlier one of its name, which was removed.
func uid(changes []change, name string, moment float64) string {
	removed := 0
	for _, c := range changes {
		if c.resource == pods && c.name == name && c.gone && c.effect <= moment {
			removed++
		}
	}
	if removed == 0 {
		return "u-" + name
	}
	return "u-" + name + "#" + strconv.Itoa(removed)
}

// markOf is the mark a Pod was made with: what the row asks for, or the new one of a rollout.
func markOf(row rows.ClusterRow, name string) string {
	for _, p := range row.Pods {
		if p.Name == name {
			return p.Mark
		}
	}
	return "w2"
}

func nodePod(name, uid, mark string) record.NodePod {
	return record.NodePod{Sandbox: "s-" + name, Name: name, UID: uid, Mark: mark,
		Containers: record.Containers{{Name: "pause", State: record.StateRunning}}}
}

func (c *client) node(start, end float64) record.NodeReading {
	reading := record.NodeReading{Asked: record.Asked{Start: at(start), End: at(end), OK: true}}
	state := stateAt(c.changes, start)
	for _, name := range c.pods {
		if _, there := state[id{pods, name}]; there {
			reading.Items = append(reading.Items, nodePod(name, uid(c.changes, name, start), markOf(c.m.row, name)))
		}
	}
	return reading
}

// The attempts and start times of the programs before we have restarted any.
func firstPrograms() record.Programs {
	static := func(start float64) record.StaticPod {
		return record.StaticPod{State: record.StateRunning, Start: at(start)}
	}
	service := func(start float64) record.Service {
		return record.Service{State: record.ServiceActive, Start: at(start)}
	}
	return record.Programs{Etcd: static(0.02), APIServer: static(0.03), ControllerManager: static(0.04),
		Scheduler: static(0.05), Kubelet: service(0.06), Minus: service(0.01)}
}

// programs is what the programs are at a moment: the ones that we restart are away for a while
// and then have a new start, and the API server a new attempt.
func (c *client) programs(start, end float64) record.ProgramReading {
	p := firstPrograms()
	for _, o := range c.m.outages {
		switch {
		case at(start) >= o.Start+at(1):
			p.Etcd.State, p.Etcd.Start = record.StateRunning, o.Start+at(1)
		case at(start) >= o.Start:
			p.Etcd.State = record.StateExited
		}
	}
	api, kubelet := c.m.restarts[0], c.m.restarts[1]
	switch {
	case at(start) >= api.Start+at(30):
		p.APIServer.Attempt, p.APIServer.Start = 1, api.Start+at(30)
	case at(start) >= api.Start:
		p.APIServer.State = record.StateExited
	}
	switch {
	case at(start) >= kubelet.Start+at(5):
		p.Kubelet.Start = kubelet.Start + at(5)
	case at(start) >= kubelet.Start:
		p.Kubelet.State = "activating"
	}
	return record.ProgramReading{Asked: record.Asked{Start: at(start), End: at(end), OK: true}, Programs: &p}
}
