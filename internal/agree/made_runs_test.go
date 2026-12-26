//go:build madeevidence

package agree

// The made-up runs of all nine rows, as folders. lab/test-evidence.sh packs them into a release of
// its own, because the 81 real runs are not in git. It is behind a build tag: it checks nothing.

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestWriteMadeRuns(t *testing.T) {
	out := os.Getenv("MADE_RUNS")
	if out == "" {
		t.Fatal("MADE_RUNS names no folder to write the runs into")
	}
	for _, row := range rows.All() {
		for i := range allRuns {
			id := fmt.Sprintf("row%d-%d", row.Number, i)
			dir := filepath.Join(out, string(variants[i/runsPerVariant])+"-"+id)
			f := oneOfNine(row.Number, i, id)
			version(f, "v1.37.0") // the table wants the version that real metrics carry
			// version puts it last, and the times of metrics may not go back.
			slices.SortStableFunc(f.metrics.Lines, func(a, b record.Metric) int { return cmp.Compare(a.T, b.T) })
			f.writeTo(t, dir)
		}
	}
}
