package clusterverdict

// Whether all the alert rules were looked at. Any folder with one rule passes package noticed, and
// then no alert names a metric, which looks like the news that nobody was told. The folder wanted is
// that of the pinned chart, as for the rows of one API server. lab/cluster is not it: it holds what
// the Prometheus of a cluster loads, and none of those alerts reads a counter of the API server.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

const (
	// chartAlerts is how many names the alerts of the pinned chart have. It has more rules than
	// names. A test holds this number against the chart.
	chartAlerts = 140
	// apiServerAlert is an alert of the chart that reads a counter of the API server.
	apiServerAlert = "KubeAPITerminatedRequests"
)

// alertLine begins an alert, as package noticed reads it.
var alertLine = regexp.MustCompile(`(?m)^\s*- alert:\s*(\S+)`)

// readAlertNames reads the names of the alerts in every file below dir.
func readAlertNames(dir string) (map[string]bool, error) {
	names := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := os.ReadFile(path)
		for _, found := range alertLine.FindAllSubmatch(text, -1) {
			names[string(found[1])] = true
		}
		return err
	})
	return names, err
}

// checkRules wants the alert rules of the whole chart, and says in the row how many names there were.
func (r *Row) checkRules(rulesDir string) {
	names, err := readAlertNames(rulesDir)
	if err != nil {
		// No test reaches this: package noticed has just read every file of the folder.
		r.refuse("rule: the alert rules can be counted: %s", shortened(err.Error(), rulesDir))
		return
	}
	r.AlertNames = len(names)
	if len(names) >= chartAlerts && names[apiServerAlert] {
		return
	}
	with := "without"
	if names[apiServerAlert] {
		with = "with"
	}
	r.refuse("rule: who noticed is said with all the alert rules of the pinned chart: %d names or more, "+
		"%s among them. Give -rules the folder that lab/fetch.sh rules makes, not lab/cluster: "+
		"read %d names, %s %s", chartAlerts, apiServerAlert, len(names), with, apiServerAlert)
}
