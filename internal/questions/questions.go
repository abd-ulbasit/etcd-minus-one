// Package questions answers the questions of the PRD about one run B, from observation.jsonl:
// does every answer include the confirmed writes, do get, list and the watch agree when all is
// quiet, and did the watch see each change in order, exactly once. In a row that pages through a
// list there is a fourth: does page two show the rest of the list as it was at page one, or is it
// refused as expired. In that row it takes the place of the first two for page two.
//
// It exists so that what Kubernetes showed is judged by fixed rules and not by someone reading a
// file. If it were wrong one way, a cluster that lost a change would get three times yes. If it
// were wrong the other way, our own slow or cut off recording would be told as a broken promise.
// So a run with a hole, or with nothing to check somewhere, is "cannot judge" and never yes.
//
// Only the objects keep and ghost count. Versions are compared only for equality. Every time is a
// start, end, t or ready field of the file, all from one clock.
//
// A file of format 2 also says which writes an answer includes: each create and update adds its
// own mark to the object. It must also have a second client, watch 3, which opens after the row's
// steps.
//
// Writes that overlap. Only a row with two updates of ghost at once (row 5) may have them. Nothing
// says which of the two etcd did first, so either order is right: this is linearizability for one
// object and two writes. The smallest example: ghost is created, then updates A and B are under way
// at the same time, and both are confirmed. A later get may show the version of A or of B, and it
// must show both marks. While only A is confirmed it must show the mark of A and may show that of B.
// The watch may show A and B in either order, each once. Every answer is judged alone: two answers
// that imply different orders are caught only by question 2, in one quiet round.
package questions

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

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

// Report answers the questions. Healed is empty when nothing was wrong in any round, and
// also when some of it could not be judged.
type Report struct {
	Confirmed, Agreement, InOrder Result
	// Pages is question 4. It is nil for a row without pages, which gives no answer to it.
	Pages  *Result
	Healed Healed
}

// Judge answers the three questions about one run of row 1, which has no pages.
func Judge(o record.Observation) Report {
	return JudgeRow(o, rows.All()[0])
}

// JudgeRow answers them about one run of this row. The file does not say its row, and the row says
// which writes are its steps and where they end.
func JudgeRow(o record.Observation, row rows.Row) Report {
	r, err := readRun(o, row)
	if err != nil {
		cannot := Result{CannotJudge, err.Error()}
		report := Report{Confirmed: cannot, Agreement: cannot, InOrder: cannot}
		if paged(row) {
			report.Pages = &cannot
		}
		return report
	}
	order, stalledAt := r.inOrder()
	report := Report{Confirmed: r.confirmed(), Agreement: r.agreement(stalledAt), InOrder: order, Pages: r.pages()}
	if stalledAt == 0 && r.missedBySecond() == 0 {
		report.Healed = r.healed()
	}
	return report
}
