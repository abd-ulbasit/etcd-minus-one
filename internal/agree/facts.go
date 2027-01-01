package agree

// What a table of many rows takes from a verdict. Nothing is judged here: package table shows what
// this package found, and must not read the files a second time.

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// The times agree holds every run of a set against, for a table to say.
const (
	Watched     = watched
	CleanupLow  = cleanupLow
	CleanupHigh = cleanupHigh
)

// Facts is what one run showed. After a run that was not judged, only ID, Variant and Commit are set.
type Facts struct {
	ID      string
	Variant fired.Variant
	Commit  string
	// Kubernetes is the version the API server's metrics say, "" when they say none.
	Kubernetes string
	Change     string // what the row's change does, such as "delete"
	ChangedAt  int64  // when the change began, in microseconds since 1970
	Checker    storejudge.Result
	Answers    []questions.Result // by question, from 1. A row with pages has a fourth.
	Healed     questions.Healed
	After      time.Duration // from the confirmed change to the round from which all are right, or 0
	// Outcome is what the runs of one variant must have in common for the set to agree.
	Outcome string
}

// Facts gives what the run showed.
func (r Run) Facts() Facts {
	var commits []string
	for _, c := range r.files.Commits {
		commits = append(commits, c.Value)
	}
	f := Facts{ID: r.files.ID, Variant: r.files.Variant, Commit: eachOnce(commits), Kubernetes: r.kubernetes}
	if r.judged {
		f.Change, f.ChangedAt = r.files.change.Op, r.files.change.Start
		f.Checker, f.Answers = r.etcd, asked(r.answers)
		f.Healed, f.Outcome = r.answers.Healed, outcomeOf(r)
		// Without a round from which all are right there is no time: agree's field then holds another round.
		if r.answers.Healed.Round > 0 {
			f.After = r.healedAfter
		}
	}
	return f
}

// eachOnce names each value once, so that two of them cannot pass for one.
func eachOnce(values []string) string {
	slices.Sort(values)
	return strings.Join(slices.Compact(values), " and ")
}

var gitVersion = regexp.MustCompile(`(?:^|,)git_version="([^"]*)"`)

// KubernetesOf is the version that the API server's metrics name, "" for none.
func KubernetesOf(m record.Metrics) string {
	var versions []string
	for _, line := range m.Lines {
		if found := gitVersion.FindStringSubmatch(line.Labels); line.Name == "kubernetes_build_info" && found != nil {
			versions = append(versions, found[1])
		}
	}
	return eachOnce(versions)
}

// Blocking is the reasons to refuse the set that a table cannot show. It leaves out two: runs of one
// variant that disagree, which a table shows run by run, and a twin that answers no, which is slowness
// and not a broken promise.
func (a Agreement) Blocking() []string {
	return slices.DeleteFunc(slices.Clone(a.Refusals), func(reason string) bool {
		return slices.Contains(a.shown, reason)
	})
}

// Compared is who noticed, also for a set that is refused for one of the two reasons Blocking leaves
// out. rulesDir is as in AgreeRow. The rules are returned to name the alerts of a metric.
func (a Agreement) Compared(rulesDir string) ([]noticed.Row, noticed.Rules, error) {
	var rules noticed.Rules
	if blocking := a.Blocking(); len(blocking) > 0 {
		return nil, rules, errors.New("comparing who noticed: " + strings.Join(blocking, "; "))
	}
	if rulesDir != "" {
		var err error
		if rules, err = noticed.ReadRules(rulesDir); err != nil {
			return nil, rules, err
		}
	}
	found, err := a.compare()
	return found, rules, err
}

// compare holds the signals of the breaks against those of the twins and of the clean runs. Every run
// has to be judged.
func (a Agreement) compare() ([]noticed.Row, error) {
	sets := map[fired.Variant][]noticed.Set{}
	for _, run := range a.Runs {
		sets[run.files.Variant] = append(sets[run.files.Variant], run.signals)
	}
	return noticed.Compare(sets[fired.Break], sets[fired.Twin], sets[fired.Clean])
}
