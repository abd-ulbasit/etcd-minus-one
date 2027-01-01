package clusterverdict

// How many alert rules were read. Any folder with one rule passes package noticed, and then no alert
// names any metric, which looks like the news that nobody was told.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// loadedAlerts is how many alerts the Prometheus of a cluster loads: those of the pinned chart that
// read kube-state-metrics, 35, and our own one. lab/cluster/rules.yaml holds them, and a test holds
// this number against it.
const loadedAlerts = 36

// alertLine begins an alert, as package noticed reads it.
var alertLine = regexp.MustCompile(`(?m)^\s*- alert:\s*(\S+)`)

// countAlertRules counts the names of alerts in every file below dir. A name counts once: lab/cluster
// also holds the script that writes the rules, and one alert stands in it too.
func countAlertRules(dir string) (int, error) {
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
	return len(names), err
}
