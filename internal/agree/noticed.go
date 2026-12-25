package agree

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// whoNoticed compares the signals of the three breaks with those of the three twins and of the three
// clean runs. A run whose signals cannot be read is a reason to refuse, and a refused set gives no
// table.
func (a *Agreement) whoNoticed(rulesDir string) {
	var rules noticed.Rules
	if rulesDir != "" {
		var err error
		if rules, err = noticed.ReadRules(rulesDir); err != nil {
			a.refuse("%v", err)
		}
	}
	sets := map[fired.Variant][]noticed.Set{}
	change := "" // what the change of these runs does: they are of one row
	for _, run := range a.Runs {
		if !run.judged {
			continue // its reasons are listed already
		}
		if run.blind != nil {
			a.refuse("%s: who noticed: %v", run.Dir, run.blind)
		}
		sets[run.files.Variant] = append(sets[run.files.Variant], run.signals)
		change = run.files.change.Op
	}
	if len(a.Refusals) > 0 {
		return
	}
	table, err := noticed.Compare(sets[fired.Break], sets[fired.Twin], sets[fired.Clean])
	if err != nil {
		a.refuse("%v", err)
		return
	}
	a.Noticed = append([]string{noticed.Note(change)}, tell(table, rulesDir, rules)...)
}

func signalsOf(run Run) (noticed.Set, error) {
	log, err := runfolder.Open(filepath.Join(run.Dir, "b", "apiserver-1.log"))
	if err != nil {
		return nil, fmt.Errorf("b/apiserver-1.log: %w", err)
	}
	defer log.Close()
	// A judged run has its change and exactly one restart.
	window := noticed.Window{Change: run.files.change.Op, From: run.files.change.Start,
		To: restartsOf(run.files.Observation)[0].Start}
	return noticed.Signals(run.files.Observation.Run.ID, window, run.files.Metrics, log)
}

func tell(table []noticed.Row, rulesDir string, rules noticed.Rules) []string {
	var lines []string
	if rulesDir == "" {
		lines = append(lines, "No folder of alert rules was given (-rules), so no alert was looked up.")
	}
	if len(table) == 0 {
		lines = append(lines, "No signal was in more of the breaks than of the twins and than of the clean runs.")
	}
	for _, row := range table {
		lines = append(lines, row.String())
		if rulesDir == "" || row.Kind != noticed.Metric {
			continue
		}
		alerts := rules.Naming(row.Name)
		if len(alerts) == 0 {
			lines = append(lines, "  no alert of these rules names "+row.Name)
		} else {
			lines = append(lines, "  alerts that name "+row.Name+": "+strings.Join(alerts, ", "))
		}
	}
	return lines
}
