//go:build madeevidence

package agree

// The made-up runs of all nine rows, as folders, because the 81 real runs are not in git.
// lab/test-evidence.sh packs them into a release of its own. The tests of package table and of
// cmd/verdict, and scripts/held-test.sh, ask for those of one row with MADE_ROW: test code cannot be
// imported, and these builders are test code. It is behind a build tag: it checks nothing.

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestWriteMadeRuns(t *testing.T) {
	out := os.Getenv("MADE_RUNS")
	if out == "" {
		t.Fatal("MADE_RUNS names no folder to write the runs into")
	}
	only := os.Getenv("MADE_ROW") // "" for every row
	for _, row := range rows.All() {
		if only != "" && only != strconv.Itoa(row.Number) {
			continue
		}
		for i := range allRuns {
			id := fmt.Sprintf("row%d-%d", row.Number, i)
			dir := filepath.Join(out, string(variants[i/runsPerVariant])+"-"+id)
			f := oneOfNine(row.Number, i, id)
			// As lab/rows.sh writes it: scripts/held.sh reads it as text.
			f.want = fmt.Sprintf(`{"row": %d, "variant": "%s", "run": "%s"}`+"\n", row.Number, variants[i/runsPerVariant], id)
			version(f, "v1.37.0") // the table wants the version that real metrics carry
			// version puts it last, and the times of metrics may not go back.
			slices.SortStableFunc(f.metrics.Lines, func(a, b record.Metric) int { return cmp.Compare(a.T, b.T) })
			f.writeTo(t, dir)
		}
	}
}
