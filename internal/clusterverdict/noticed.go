package clusterverdict

// Who noticed, in one run and in a row. Package noticed reads the signals and compares the runs. Here
// what it said is only carried to the comparison and shown. It decides nothing.

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// hear reads who noticed. A run whose signals cannot be read is refused: otherwise a table could say
// that nobody noticed when nothing was read. A gap in the alerts is no reason: Alerts says it.
func (r *Run) hear(f *runfolder.Cluster) {
	log, err := runfolder.Open(filepath.Join(f.Dir, "b", "apiserver-1.log"))
	// No test reaches this: the folder has read the same file to its end, and a folder with a
	// problem is not judged.
	if err != nil {
		f.Fail("b/apiserver-1.log: %v", err)
		return
	}
	defer log.Close()
	raised, err := noticed.ClusterSignals(f.ID, f.Lines, f.Metrics, log, f.Alerts)
	if err != nil {
		f.Fail("b: rule: who noticed can be read: %v", err)
		return
	}
	r.heard = raised
	r.Signals = sorted(raised.Signals)
	heard := raised.Alerts
	r.Alerts = Alerts{Answered: heard.Answered, Why: heard.Why, Fired: names(heard.Fired),
		Unanswered: names(heard.Unanswered), Later: names(heard.Later), HeardLater: heard.HeardLater,
		LaterGap: heard.LaterGap, LaterWhy: heard.LaterWhy, Pending: names(heard.Pending)}
}

// names are the alerts of a set, in order.
func names(set noticed.Set) []string {
	var all []string
	for _, s := range sorted(set) {
		all = append(all, s.Name)
	}
	return all
}

// sorted gives the signals of a set in one order, whatever order the map has.
func sorted(set noticed.Set) []Signal {
	var all []Signal
	for s := range set {
		all = append(all, Signal{s.Kind, s.Name, s.Labels})
	}
	slices.SortFunc(all, func(a, b Signal) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Labels, b.Labels))
	})
	return all
}

// whoNoticed compares the nine runs. A refused row says nothing about it. A row without alert rules
// is refused: "no alert names this metric" must not be said where nobody looked.
func (r *Row) whoNoticed(rulesDir string) {
	rules, err := noticed.ReadRules(rulesDir)
	if err != nil {
		reason := err.Error()
		if rulesDir != "" {
			reason = shortened(reason, rulesDir)
		}
		r.refuse("rule: the alert rules can be read: %s", reason)
	} else {
		r.checkRuleCount(rulesDir)
	}
	if len(r.Refusals) > 0 {
		return
	}
	raised := map[fired.Variant][]noticed.Raised{}
	for _, run := range r.Runs {
		raised[run.Variant] = append(raised[run.Variant], run.heard)
	}
	compared, err := noticed.CompareCluster(raised[fired.Break], raised[fired.Twin], raised[fired.Clean])
	// No test reaches this: a row that is not refused has three runs of each variant.
	if err != nil {
		r.refuse("rule: who noticed can be compared: %v", err)
		return
	}
	for _, row := range compared.Signals {
		count := SignalCount{Signal: Signal{row.Kind, row.Name, row.Labels},
			Runs: Counts{row.Breaks, row.Twins, row.Clean}, Noticed: row.Noticed()}
		if row.Kind == noticed.Metric {
			count.Alerts = rules.Naming(row.Name)
		}
		r.Signals = append(r.Signals, count)
	}
	r.Alerts = compared.Alerts
}

// checkRuleCount wants at least as many rules as the clusters load, and says in the row how many
// there were.
func (r *Row) checkRuleCount(rulesDir string) {
	var err error
	if r.AlertRules, err = countAlertRules(rulesDir); err != nil {
		// No test reaches this: package noticed has just read every file of the folder.
		r.refuse("rule: the alert rules can be counted: %s", shortened(err.Error(), rulesDir))
		return
	}
	if r.AlertRules < loadedAlerts {
		r.refuse("rule: the alert rules are at least those the clusters load: read %d, want %d or more",
			r.AlertRules, loadedAlerts)
	}
}
