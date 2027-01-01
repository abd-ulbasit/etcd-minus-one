// Package cluster answers the questions of the PRD about one run B in a whole cluster, from
// cluster.jsonl and the list of all confirmed writes, for each of the three steps of healing.
// Question 1: does every get and list show our confirmed writes, no version older than the object's
// last confirmed write, whoever made it, and no object whose removal was confirmed?
// Question 5: does the node run exactly the Pods that were asked for, each with its mark?
// Question 6: do get and list agree, and does the node run exactly the Pods they show as running?
//
// It exists so that what a cluster showed is judged by fixed rules and not by someone reading a
// file. If it were wrong one way, a cluster that kept an old object would get three times yes. If it
// were wrong the other way, other programs' writes or our own slow recording would be told as a
// broken promise. So a run with a hole is "cannot judge" and never yes.
//
// Every time is from one clock, in microseconds. "Confirmed before" is about the start of the get
// or list, "began after" about its end: a write that is under way may be shown or not.
package cluster

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// Write is one confirmed write of an object, whoever made it. Resource is as in record, and with
// Name it says which object was written. The list of a run has every such write, ours too.
type Write struct {
	Resource, Name string
	// Version is the resource version the write gave: a whole number of any length. Every write has
	// one, a delete too. The API server answers the delete of a StatefulSet or Deployment without a
	// version, so the list takes it from the log of minus.
	Version          string
	Asked, Confirmed int64
	// Gone says that the object was not there after the write. Marking it for deletion is not that.
	Gone bool
}

// StepReport is the answers for one step.
type StepReport struct {
	Confirmed questions.Result // question 1
	Runs      questions.Result // question 5
	Agrees    questions.Result // question 6
	// RightFrom is when the first round began from which on every answer in the step, to all three
	// questions, was right, also before it counted. The pair after an outage counts as a round. A
	// difference between the node and the lists that only one round shows is not a wrong answer, and
	// neither is a get, list or reading that failed before it counted. It is 0 when the last round
	// has a wrong answer, and when the step has a hole.
	RightFrom int64
	// Restarts are those of the controller manager and the scheduler that are excused.
	Restarts []Restart
	// Numbers are those of the StatefulSet or Deployment at the end of the step. They decide
	// nothing.
	Numbers *record.Rollout
}

// Report has the steps in order: the first, the one that begins with the restart of the API
// server, and the one that begins with the restart of the kubelet.
type Report struct {
	Steps [steps]StepReport
}

// Judge answers the questions about one run of this row. The file does not say its row. The run
// must be as record.ReadCluster accepts it.
func Judge(c record.Cluster, writes []Write, row rows.ClusterRow) Report {
	var report Report
	r, err := readRun(c, writes, row)
	for step := range report.Steps {
		if err != nil {
			report.Steps[step] = unjudged(err.Error())
			continue
		}
		report.Steps[step] = r.judge(step)
	}
	return report
}

// judge answers the questions for one step. A hole goes before every answer, also before a "no":
// a run with one is not accepted, whatever else it shows.
func (r *run) judge(step int) StepReport {
	var report StepReport
	if hole := r.hole(step); hole != "" {
		report = unjudged(hole)
	} else {
		var wrong1, wrong5, wrong6 map[int]bool
		report.Confirmed, wrong1 = r.confirmed(step)
		report.Runs, wrong5 = r.nodeRuns(step)
		report.Agrees, wrong6 = r.getAndList(step)
		report.RightFrom = r.rightFrom(step, wrong1, wrong5, wrong6)
	}
	report.Restarts, report.Numbers = r.restarted[step], r.numbers(step)
	return report
}

// unjudged is a step of which no question can be answered, and why.
func unjudged(reason string) StepReport {
	return StepReport{Confirmed: cannot(reason), Runs: cannot(reason), Agrees: cannot(reason)}
}

func yes() questions.Result { return questions.Result{Verdict: questions.Yes} }

func no(reason string) questions.Result {
	return questions.Result{Verdict: questions.No, Reason: reason}
}

func cannot(reason string) questions.Result {
	return questions.Result{Verdict: questions.CannotJudge, Reason: reason}
}
