package clusterverdict

// What is read out of the files and the reports of the other judges into a Run. Nothing here decides.

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// takeTimes reads from cluster.jsonl the times that the length rule and the steps need.
func (r *Run) takeTimes(c record.Cluster) {
	// The create of end is no request of the row. The package that answers the questions says which
	// line it is, so that the length rule leaves out the same one.
	end := cluster.EndWrite(c.Lines)
	for i, line := range c.Lines {
		switch l := line.(type) {
		case record.Request:
			if r.FirstRequest == 0 || l.Start < r.FirstRequest {
				r.FirstRequest = l.Start
			}
			if i != end {
				r.LastStart = max(r.LastStart, l.End)
			}
		case record.Outage:
			r.LastStart = max(r.LastStart, l.Ready)
		case record.Step:
			r.Restarts = append(r.Restarts, Restart{l.What, l.Start, l.Ready})
		case record.Round:
			r.End = max(r.End, l.End)
		}
	}
}

// bothRestarts says that there are the restart of the API server and then that of the kubelet.
func (r *Run) bothRestarts() bool {
	return len(r.Restarts) == 2 && r.Restarts[0].What == record.StepAPIServer &&
		r.Restarts[1].What == record.StepKubelet
}

func (r *Run) takeSteps(report cluster.Report) {
	for i, s := range report.Steps {
		step := Step{Number: i + 1, Confirmed: answerOf(s.Confirmed), Runs: answerOf(s.Runs),
			Agrees: answerOf(s.Agrees), RightFrom: s.RightFrom, Numbers: s.Numbers}
		for _, restart := range s.Restarts {
			step.Unasked = append(step.Unasked, Unasked{restart.Program, restart.What, restart.At})
		}
		// Without both restarts there is no telling where a step begins and ends.
		if r.bothRestarts() {
			bounds := []int64{r.FirstRequest, r.Restarts[0].Start, r.Restarts[1].Start, r.End}
			step.From, step.To = bounds[i], bounds[i+1]
		}
		r.Steps = append(r.Steps, step)
	}
}

func answerOf(q questions.Result) Answer { return Answer{q.Verdict.String(), q.Reason} }

// watches are the lines of the audit log about watches that began once a restart of ours had begun.
// after names the last restart that had begun by then.
func watches(audit []record.AuditEvent, restarts []Restart) []Watch {
	var all []Watch
	for _, e := range audit {
		if e.Verb != "watch" {
			continue
		}
		after := ""
		for _, restart := range restarts {
			if e.Start >= restart.Start {
				after = restart.What
			}
		}
		if after == "" {
			continue
		}
		all = append(all, Watch{After: after, Stage: e.Stage, Verb: e.Verb, User: e.User, Resource: e.Resource,
			Namespace: e.Namespace, Name: e.Name, Subresource: e.Subresource, URI: e.URI, Start: e.Start,
			End: e.End, Code: e.Code, Message: e.Message, Answer: e.Answer})
	}
	return all
}

// takePods gives each step the Pods of its last round. A step without times gets none.
func (r *Run) takePods(c record.Cluster) {
	for i := range r.Steps {
		r.Steps[i].Pods = lastPods(c, r.Steps[i].From, r.Steps[i].To)
	}
}
