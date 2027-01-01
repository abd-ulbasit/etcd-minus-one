package clusterverdict

import (
	"path/filepath"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestGoodRuns(t *testing.T) {
	t.Parallel()
	for _, row := range rows.Cluster() {
		for _, variant := range variants {
			f := newFixture(row.Number, variant, "id1")
			f.build()
			dir := filepath.Join(t.TempDir(), "run")
			f.writeTo(t, dir)
			run := Judge(dir)
			if !run.Accepted {
				t.Errorf("row %d, %s: %q", row.Number, variant, run.Refusals)
			}
		}
	}
}
