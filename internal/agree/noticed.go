package agree

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// whoNoticed compares the signals of three breaks with those of the six other runs. A run whose
// signals cannot be read is a reason to refuse, and a refused set gives no table.
func (a *Agreement) whoNoticed(rulesDir string) {
	var rules noticed.Rules
	if rulesDir != "" {
		var err error
		if rules, err = noticed.ReadRules(rulesDir); err != nil {
			a.refuse("%v", err)
		}
	}
	var breaks, others []noticed.Set
	for _, run := range a.Runs {
		if !run.judged {
			continue // its reasons are listed already
		}
		signals := run.signals
		if run.blind != nil {
			a.refuse("%s: who noticed: %v", run.Dir, run.blind)
		}
		if run.files.Variant == fired.Break {
			breaks = append(breaks, signals)
		} else {
			others = append(others, signals)
		}
	}
	if len(a.Refusals) > 0 {
		return
	}
	rows, err := noticed.Compare(breaks, others)
	if err != nil {
		a.refuse("%v", err)
		return
	}
	a.Noticed = tell(rows, rulesDir, rules)
}

func signalsOf(run Run) (noticed.Set, error) {
	log, err := runfolder.Open(filepath.Join(run.Dir, "b", "apiserver-1.log"))
	if err != nil {
		return nil, fmt.Errorf("b/apiserver-1.log: %w", err)
	}
	defer log.Close()
	return noticed.Signals(run.files.Observation, run.files.Metrics, log)
}

func tell(rows []noticed.Row, rulesDir string, rules noticed.Rules) []string {
	lines := []string{noticed.Note}
	if rulesDir == "" {
		lines = append(lines, "No folder of alert rules was given (-rules), so no alert was looked up.")
	}
	if len(rows) == 0 {
		lines = append(lines, "No signal was more frequent in the breaks than in the other runs.")
	}
	for _, row := range rows {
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
