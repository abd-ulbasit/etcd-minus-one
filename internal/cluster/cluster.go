// Package cluster answers the questions of the PRD about one run B in a whole cluster, from
// cluster.jsonl and the list of all confirmed writes, for each of the three steps of healing.
// Question 1: does every get and list show our confirmed writes, no version older than the object's
// last confirmed write, whoever made it, and no object whose removal was confirmed?
//
// It exists so that what a cluster showed is judged by fixed rules and not by someone reading a
// file. If it were wrong one way, a cluster that kept an old object would get three times yes. If it
// were wrong the other way, other programs' writes or our own slow recording would be told as a
// broken promise. So a run with a hole is "cannot judge" and never yes.
//
// A yes of this package is not yet final. Not looked at yet: a new attempt or start time of a
// program that nobody asked for (etcd, minus, the API server, the scheduler and the others), a node
// or programs that were never read or not between the two lists, and a Pod that the node names and
// no get asks for. Questions 5 and 6 are not asked yet either.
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
	Confirmed questions.Result
	// RightFrom is when the first round began from which on every answer in the step was right. The
	// pair after an outage counts as a round. It is 0 when the last round has a wrong answer, and
	// when the step has a hole.
	RightFrom int64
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
			report.Steps[step].Confirmed = cannot(err.Error())
			continue
		}
		report.Steps[step] = r.judge(step)
	}
	return report
}

// judge answers the questions for one step. A hole goes before every answer, also before a "no":
// a run with one is not accepted, whatever else it shows.
func (r *run) judge(step int) StepReport {
	if hole := r.hole(step); hole != "" {
		return StepReport{Confirmed: cannot(hole)}
	}
	confirmed, rightFrom := r.confirmed(step)
	return StepReport{Confirmed: confirmed, RightFrom: rightFrom}
}

func yes() questions.Result { return questions.Result{Verdict: questions.Yes} }

func no(reason string) questions.Result {
	return questions.Result{Verdict: questions.No, Reason: reason}
}

func cannot(reason string) questions.Result {
	return questions.Result{Verdict: questions.CannotJudge, Reason: reason}
}
