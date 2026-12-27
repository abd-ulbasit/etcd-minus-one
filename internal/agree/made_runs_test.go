//go:build madeevidence

package agree

// The way into writeMadeRuns for the scripts: lab/test-evidence.sh packs the runs of all nine rows
// into a release of its own, and scripts/made-row1.sh writes those of row 1 again. It is behind a build
// tag: it checks nothing.

import (
	"os"
	"strconv"
	"testing"
)

func TestWriteMadeRuns(t *testing.T) {
	out := os.Getenv("MADE_RUNS")
	if out == "" {
		t.Fatal("MADE_RUNS names no folder to write the runs into")
	}
	only := 0 // every row
	if text := os.Getenv("MADE_ROW"); text != "" {
		var err error
		only, err = strconv.Atoi(text)
		check(t, err)
	}
	writeMadeRuns(t, out, only)
}
