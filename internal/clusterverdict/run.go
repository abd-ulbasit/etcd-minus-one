package clusterverdict

// One run. It needs etcd's name for run A, the work of the flag in run A and in run B, the situation
// of the row, the three questions in each of the three steps, and one run ID in all files. The length
// of the run and its commit are asked of the nine together, so that a short run can be tried out.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
	"github.com/abd-ulbasit/etcd-minus-one/internal/situation"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

var variants = []fired.Variant{fired.Break, fired.Twin, fired.Clean}

func rowNumbers() []int {
	var numbers []int
	for _, row := range rows.Cluster() {
		numbers = append(numbers, row.Number)
	}
	return numbers
}

// Judge judges one folder of a cluster run from its raw files.
func Judge(dir string) Run {
	f := runfolder.ReadCluster(dir, rowNumbers())
	run := Run{Dir: shortName(dir), Row: f.RowNumber, Variant: f.Variant, ID: f.ID,
		Kubernetes: f.Kubernetes, Etcd: f.Etcd}
	for _, c := range f.Commits {
		run.Commits = append(run.Commits, Commit{c.File, c.Value})
	}
	run.takeTimes(f.Lines)
	run.Watches = watches(f.Audit, run.Restarts)
	// Without a row and a variant nothing can be held against the logs. The folder has said why.
	row, err := rows.ClusterByNumber(f.RowNumber)
	if err == nil && slices.Contains(variants, f.Variant) {
		run.judge(f, row, flags(f, row))
	}
	// Every problem names the folder, as every refusal does.
	for _, problem := range f.Problems {
		run.Refusals = append(run.Refusals, run.Dir+": "+shortened(problem, dir))
	}
	run.Accepted = len(run.Refusals) == 0
	return run
}

// flags asks package fired about both logs of minus. It gives the report about run B.
func flags(f *runfolder.Cluster, row rows.ClusterRow) (report fired.Report) {
	if f.LogA.Run.ID != "" {
		if _, err := fired.CheckCluster(f.LogA, row, f.Variant); err != nil {
			f.Fail("a/minus.jsonl: the flag: %v", err)
		}
	}
	if f.LogB.Run.ID != "" {
		var err error
		if report, err = fired.CheckCluster(f.LogB, row, f.Variant); err != nil {
			f.Fail("b/minus.jsonl: the flag: %v", err)
		}
	}
	return report
}

// judge asks the other judges about a folder that was read without a problem. A folder with one is
// not judged: an answer about it would mean nothing.
func (r *Run) judge(f *runfolder.Cluster, row rows.ClusterRow, report fired.Report) {
	if len(f.Problems) > 0 {
		return
	}
	r.Cleanups = report.Compactions
	if said := agree.KubernetesOf(f.Metrics); said != f.Kubernetes {
		f.Fail("b/metrics.jsonl: rule: the API server is of the version of Kubernetes that want.json names: "+
			"found %q, want %q", said, f.Kubernetes)
	}
	r.checkStore(f, row)
	r.hear(f)
	writes, err := situation.Check(situation.Files{Log: f.LogB, Audit: f.Audit, Cluster: f.Lines},
		row, f.Variant, report)
	if err != nil {
		f.Fail("b: the situation of the row: %v", err)
		return
	}
	r.takeSteps(cluster.Judge(f.Lines, writes, row))
	r.takePods(f.Lines)
	for _, problem := range r.wrongAnswers() {
		f.Fail("%s", problem)
	}
}

// checkStore holds etcd's name for run A against the variant. Only a break breaks a promise.
func (r *Run) checkStore(f *runfolder.Cluster, row rows.ClusterRow) {
	r.Checker = f.Saved
	want := "pass"
	if f.Variant == fired.Break {
		want = row.Name
	}
	if storejudge.Expect(f.Saved, want) != nil {
		f.Fail("a/saved: rule: etcd's checker says what the %s shows: found %s, want %q", f.Variant,
			strings.Join(strings.Fields(f.Saved.String()), " "), want)
	}
}

// wrongAnswers are the answers that the variant does not allow. A break may answer anything but
// "cannot judge": what it answers is what the run is for. A twin and a clean run answer yes.
func (r *Run) wrongAnswers() []string {
	var wrong []string
	for _, step := range r.Steps {
		for _, q := range step.questions() {
			got := q.answer.Verdict
			// Not a switch: the tool for mutation tests does not change the condition of a case.
			if r.Variant == fired.Break {
				if got != Yes && got != No {
					wrong = append(wrong, fmt.Sprintf("b: rule: a break has every question judged: step %d, "+
						"question %d: found %s, want yes or no: %s", step.Number, q.number, got, q.answer.Reason))
				}
			} else if got != Yes {
				wrong = append(wrong, fmt.Sprintf("b: rule: a %s run answers yes to every question in every "+
					"step: step %d, question %d: found %s, want yes: %s", r.Variant, step.Number, q.number, got,
					q.answer.Reason))
			}
		}
	}
	return wrong
}

type question struct {
	number int
	answer Answer
}

func (s Step) questions() []question {
	return []question{{1, s.Confirmed}, {5, s.Runs}, {6, s.Agrees}}
}
