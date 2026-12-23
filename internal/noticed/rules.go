package noticed

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The chart's rule files are templates, not YAML, so they are read as text. An alert runs from its
// "- alert:" line to the next alert, recording rule or group.
var (
	alertStart = regexp.MustCompile(`^\s*- alert:\s*(\S+)`)
	alertEnd   = regexp.MustCompile(`^\s*- (alert|record|name):`)
)

type alert struct{ name, text string }

// Rules are the alert rules of a chart.
type Rules struct{ alerts []alert }

// ReadRules reads every file below dir, which holds the unpacked chart. Finding no alert at all
// is an error: it would look like "no alert reads this metric".
func ReadRules(dir string) (Rules, error) {
	var rules Rules
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := os.ReadFile(path)
		rules.alerts = append(rules.alerts, alertsIn(string(text))...)
		return err
	})
	if err != nil {
		return Rules{}, fmt.Errorf("reading the alert rules in %s: %w", dir, err)
	}
	if len(rules.alerts) == 0 {
		return Rules{}, fmt.Errorf("no alert rule in %s: run lab/fetch.sh rules", dir)
	}
	return rules, nil
}

func alertsIn(text string) []alert {
	var alerts []alert
	inside := false
	for _, line := range strings.Split(text, "\n") {
		if found := alertStart.FindStringSubmatch(line); found != nil {
			alerts = append(alerts, alert{name: found[1]})
			inside = true
		} else if alertEnd.MatchString(line) {
			inside = false
		}
		if inside {
			alerts[len(alerts)-1].text += line + "\n"
		}
	}
	return alerts
}

// Naming returns the names of the alerts that hold the metric as a whole word, sorted. A histogram
// is noticed by its _count, but an alert may read its buckets or its sum: those count too.
func (r Rules) Naming(metric string) []string {
	names := regexp.QuoteMeta(metric)
	if base, ok := strings.CutSuffix(metric, "_count"); ok {
		names = regexp.QuoteMeta(base) + "_(count|sum|bucket)"
	}
	// A colon is part of a name: the names of recording rules have them.
	word := regexp.MustCompile(`(^|[^A-Za-z0-9_:])` + names + `($|[^A-Za-z0-9_:])`)
	var found []string
	for _, a := range r.alerts {
		if word.MatchString(a.text) {
			found = append(found, a.name)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}
