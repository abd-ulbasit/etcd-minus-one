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

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

//go:embed cannot-fire.txt
var cannotFire string

var loadedAlert = regexp.MustCompile(`(?m)^\s*- alert:\s*(\S+)`)

// alertCounts is what the table says about the loaded alerts of one row.
type alertCounts struct{ loaded, canFire int }

// countCanFire reads the rules that a cluster loads from the file at path, and counts for each row
// those that the list does not name. Our own rule, which fires all the time, is not counted.
func countCanFire(path string, rowNumbers []int) (map[int]alertCounts, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the alert rules that the cluster loads: %w", err)
	}
	var loaded []string
	for _, found := range loadedAlert.FindAllStringSubmatch(string(text), -1) {
		if found[1] != noticed.OwnAlert && !slices.Contains(loaded, found[1]) {
			loaded = append(loaded, found[1])
		}
	}
	if len(loaded) == 0 {
		return nil, fmt.Errorf("no alert rule in the file that the cluster loads its rules from")
	}
	counts := map[int]alertCounts{}
	for _, n := range rowNumbers {
		counts[n] = alertCounts{loaded: len(loaded), canFire: len(loaded)}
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
				c.canFire--
				counts[n] = c
			}
		}
	}
	return nil
}
