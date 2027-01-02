package table

// How many of the loaded alerts can fire in the cluster of a row. The second table says it beside
// "who noticed", because an alert that can not fire is no witness. Both numbers come from files of
// the repository: the rules that the cluster loads, and the list of those that can not fire.

import (
	_ "embed"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

//go:embed cannot-fire.txt
var cannotFire string

var loadedAlert = regexp.MustCompile(`(?m)^\s*- alert:\s*(\S+)`)

// alertCounts is what the table says about the loaded alerts of one row. never has those that cannot
// fire in it, each with its reason.
type alertCounts struct {
	loaded int
	never  map[string]string
}

func (c alertCounts) canFire() int { return c.loaded - len(c.never) }

// countCanFire reads the rules that a cluster loads from the file at path, and counts for each row
// those that the list does not name. Our own rule, which fires all the time, is not counted.
func countCanFire(path string, rowNumbers []int) (map[int]alertCounts, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the alert rules that the cluster loads: %w", err)
	}
	var loaded []string
	for _, found := range loadedAlert.FindAllStringSubmatch(string(text), -1) {
		if found[1] != noticed.OwnAlert {
			loaded = append(loaded, found[1])
		}
	}
	if len(loaded) == 0 {
		return nil, fmt.Errorf("no alert rule in the file that the cluster loads its rules from")
	}
	counts := map[int]alertCounts{}
	for _, n := range rowNumbers {
		counts[n] = alertCounts{len(loaded), map[string]string{}}
	}
	return counts, takeOff(counts, loaded, cannotFire)
}

// takeOff takes each alert of the list off the rows it names. A name that is not loaded is an error:
// it would be counted off although it was never counted.
func takeOff(counts map[int]alertCounts, loaded []string, list string) error {
	seen := map[string]bool{}
	for _, line := range strings.Split(list, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || !slices.Contains(loaded, fields[0]) || seen[fields[0]] {
			return fmt.Errorf("cannot-fire.txt: want a loaded alert, once, its rows and a reason: %q", line)
		}
		seen[fields[0]] = true
		for n, c := range counts {
			if fields[1] == "all" || slices.Contains(strings.Split(fields[1], ","), fmt.Sprint(n)) {
				c.never[fields[0]] = strings.Join(fields[2:], " ")
			}
		}
	}
	return nil
}

// longestStep is how long a first step may take for the list to be true. A rollout that stands still
// raises KubeDeploymentRolloutStuck after 25 minutes. One minute less, because a step is counted from
// the end of the last request, and a rollout may stand still from a little before it.
const longestStep = 24 * time.Minute

// againstTheRuns holds the list against what was seen before the restart of the API server, which is
// what it speaks of: an alert that fired there can fire. And no run may have looked so long that an
// alert of the list had the time.
func againstTheRuns(judged []clusterverdict.Row, counts map[int]alertCounts) error {
	for _, row := range judged {
		for _, run := range row.Runs {
			if took := firstStep(run); took >= longestStep {
				return fmt.Errorf("row %d: the first step of a run took %s, and cannot-fire.txt is counted for less "+
					"than %s", row.Row, took, longestStep)
			}
			for _, name := range slices.Concat(run.Alerts.Fired, run.Alerts.Unanswered) {
				if counts[row.Row].never[name] != "" {
					return fmt.Errorf("row %d: an alert fired that cannot-fire.txt says cannot fire there", row.Row)
				}
			}
		}
	}
	return nil
}
