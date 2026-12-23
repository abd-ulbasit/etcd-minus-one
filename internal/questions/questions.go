// Package questions answers the three questions of the PRD about one run B, from observation.jsonl:
// does every answer include the confirmed writes, do get, list and the watch agree when all is
// quiet, and did the watch see each change in order, exactly once.
//
// It exists so that what Kubernetes showed is judged by fixed rules and not by someone reading a
// file. If it were wrong one way, a cluster that lost a change would get three times yes. If it
// were wrong the other way, our own slow or cut off recording would be told as a broken promise.
// So a run with a hole, or with nothing to check somewhere, is "cannot judge" and never yes.
//
// Only the objects keep and ghost count. Versions are compared only for equality. Every time is a
// start, end, t or ready field of the file, all from one clock.
package questions

import "github.com/abd-ulbasit/etcd-minus-one/internal/record"

// Verdict is one answer. Its zero value is CannotJudge, so that a forgotten answer is never a yes.
type Verdict int

const (
	CannotJudge Verdict = iota
	Yes
	No
)

func (v Verdict) String() string {
	switch v {
	case Yes:
		return "yes"
	case No:
		return "no"
	}
	return "cannot judge"
}

// Result is the answer to one question. A yes has no reason, every other answer has one.
type Result struct {
	Verdict Verdict
	Reason  string
}

// Report answers the three questions. Healed is empty when nothing was wrong in any round, and
// also when some of it could not be judged.
type Report struct {
	Confirmed, Agreement, InOrder Result
	Healed                        Healed
}

// Judge answers the three questions about one run.
func Judge(o record.Observation) Report {
	r, err := readRun(o)
	if err != nil {
		cannot := Result{CannotJudge, err.Error()}
		return Report{Confirmed: cannot, Agreement: cannot, InOrder: cannot}
	}
	order, stalledAt := r.inOrder()
	report := Report{Confirmed: r.confirmed(), Agreement: r.agreement(stalledAt), InOrder: order}
	if stalledAt == 0 {
		report.Healed = r.healed()
	}
	return report
}
