package agree

// Made-up runs of the rows as folders, because the 81 real runs are not in git. Those of row 1 are
// committed in internal/table/testdata/row1, where package table, cmd/verdict and a script read them:
// these builders are test code and cannot be imported. The test here holds the committed folders to
// the builders. Without it they could stay as they were while the format or the runs change, and those
// readers would go on passing on data that nothing writes any more.

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// writeMadeRuns writes the nine folders of one row into out, or of every row when only is 0.
func writeMadeRuns(t testing.TB, out string, only int) {
	t.Helper()
	for _, row := range rows.All() {
		if only != 0 && only != row.Number {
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

// filesUnder is what every file under dir holds, unpacked and by its name without ".gz". Unpacked,
// because another gzip packs the same text into other bytes.
func filesUnder(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	found := map[string][]byte{}
	check(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		check(t, err)
		data, err := os.ReadFile(path)
		check(t, err)
		if strings.HasSuffix(name, ".gz") {
			unzipped, err := gzip.NewReader(bytes.NewReader(data))
			check(t, err)
			data, err = io.ReadAll(unzipped)
			check(t, err)
		}
		found[strings.TrimSuffix(name, ".gz")] = data
		return nil
	}))
	return found
}

func TestTheCommittedMadeRunsAreCurrent(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	writeMadeRuns(t, out, 1)
	made, committed := filesUnder(t, out), filesUnder(t, "../table/testdata/row1")
	delete(committed, "README.md")
	const again = "write them again with scripts/made-row1.sh"
	for name, data := range made {
		if !bytes.Equal(committed[name], data) {
			t.Errorf("internal/table/testdata/row1/%s is missing or not what the test code writes: %s", name, again)
		}
	}
	for name := range committed {
		if _, ok := made[name]; !ok {
			t.Errorf("internal/table/testdata/row1/%s is not written by the test code: %s", name, again)
		}
	}
}
