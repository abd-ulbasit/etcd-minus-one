package cluster

import (
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Restart is a restart of the controller manager or the scheduler that our own stop of etcd or of
// the API server may have caused. It is named and decides nothing.
type Restart struct {
	Program string
	What    string // "a new attempt" or "stopped"
	At      int64  // when the attempt began, or when the program was first read as stopped
}

// state is what one reading says about one program. A service has no attempt.
type state struct {
	running        bool
	attempt, start int64
}

// program is one of the six that are read, and what may restart it.
type program struct {
	name string
	of   func(record.Programs) state
	ours []stop // our own stops of it: each starts it anew once
	// lease has the times after our stops in which it may have ended itself: these two do when
	// they cannot renew their lease.
	lease []stop
}

func static(p record.StaticPod) state {
	return state{p.State == record.StateRunning, p.Attempt, p.Start}
}

func service(s record.Service) state {
	return state{running: s.State == record.ServiceActive, start: s.Start}
}

// programs are the six, with our stops of each. The node is not read: when it restarts, all of
// them do.
func (r *run) programs() []program {
	var outages, lease []stop
	for _, o := range r.outages {
		outages = append(outages, stop{o.Start, o.Ready})
	}
	apiServer := stop{r.restarts[0].Start, r.restarts[0].Ready}
	kubelet := stop{r.restarts[1].Start, r.restarts[1].Ready}
	for _, s := range append(slices.Clone(outages), apiServer) {
		lease = append(lease, stop{s.start, s.ready + settleTime})
	}
	return []program{
		{name: "etcd", of: func(p record.Programs) state { return static(p.Etcd) }, ours: outages},
		{name: "apiserver", of: func(p record.Programs) state { return static(p.APIServer) }, ours: []stop{apiServer}},
		{name: "controller manager", of: func(p record.Programs) state { return static(p.ControllerManager) }, lease: lease},
		{name: "scheduler", of: func(p record.Programs) state { return static(p.Scheduler) }, lease: lease},
		{name: "kubelet", of: func(p record.Programs) state { return service(p.Kubelet) }, ours: []stop{kubelet}},
		{name: "minus", of: func(p record.Programs) state { return service(p.Minus) }},
	}
}

// followPrograms walks through the readings of each program.
func (r *run) followPrograms() {
	for _, p := range r.programs() {
		r.follow(p)
	}
}

// follow holds each reading against the one before. A state in which the program does not run is
// looked at in every reading: our stop may excuse the first and not the next.
func (r *run) follow(p program) {
	var before state
	seen := false
	used := map[stop]bool{}
	for _, rd := range r.rounds {
		if !rd.Programs.OK {
			continue
		}
		now := p.of(*rd.Programs.Programs)
		if !seen {
			// The first reading says by itself whether the program was started since we began.
			before, seen = state{true, now.attempt, min(now.start, r.firstRequest)}, true
		}
		if now.attempt != before.attempt || now.start != before.start {
			r.newAttempt(p, before, now, used)
		}
		if !now.running {
			r.notRunning(p, rd.Programs.Asked, before.running)
		}
		before = now
	}
	r.notStarted(p, used)
}

// notStarted finds a stop of ours that no reading shows a new start after. Then nothing was
// restarted, and what comes from there on is not what the step is meant to show.
func (r *run) notStarted(p program, used map[stop]bool) {
	for _, s := range p.ours {
		if !used[s] {
			r.addTrouble(s.start, "%s has no new start after we stopped it at %d", called(p.name), s.start)
		}
	}
}

// called is a program as a reason names it. etcd and minus are names of their own.
func called(name string) string {
	if name == "etcd" || name == "minus" {
		return name
	}
	return "the " + name
}

// newAttempt wants a new attempt to be of a stop of ours, or of the lease.
func (r *run) newAttempt(p program, before, now state, used map[stop]bool) {
	if within(p.lease, now.start, now.start) >= 0 {
		r.name(Restart{p.name, "a new attempt", now.start})
		return
	}
	i := within(p.ours, now.start, now.start)
	// An attempt that rose by two says that one of them was not seen.
	if i < 0 || used[p.ours[i]] || now.attempt > before.attempt+1 {
		r.addTrouble(now.start, "%s has a new attempt or start time at %d, which nobody asked for", called(p.name), now.start)
		return
	}
	used[p.ours[i]] = true
}

// notRunning excuses a reading that reaches into a stop of ours, or into the time after one in
// which the lease may have ended the program.
func (r *run) notRunning(p program, asked record.Asked, ranBefore bool) {
	if within(p.ours, asked.Start, asked.End) >= 0 {
		return
	}
	if within(p.lease, asked.Start, asked.End) < 0 {
		r.addTrouble(asked.Start, "%s did not run at %d, and we had not stopped it", called(p.name), asked.Start)
		return
	}
	if ranBefore {
		r.name(Restart{p.name, "stopped", asked.Start})
	}
}

// within gives the first of these times that the span from start to end reaches into, or -1.
func within(times []stop, start, end int64) int {
	return slices.IndexFunc(times, func(s stop) bool { return end >= s.start && start <= s.ready })
}

// name keeps a restart that is excused for the report of the step it happened in.
func (r *run) name(restart Restart) {
	step := max(r.stepOf(restart.At), 0)
	r.restarted[step] = append(r.restarted[step], restart)
}
