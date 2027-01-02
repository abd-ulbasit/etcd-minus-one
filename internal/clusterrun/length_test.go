package clusterrun

// The lengths of a run are counted twice: by the client, which waits, and by the judge, which reads
// the times in the files. Here the judge reads what the client wrote.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The client is asked for exactly what the judge wants, so a wait counted from an earlier moment
// than the judge's makes a run that is too short. With the default, which is longer, it would not.
// Side by side, because the mutation tests run this again for every line they change.
func TestTheJudgeFindsEveryRunLongEnough(t *testing.T) {
	t.Parallel()
	least := Lengths{agree.Watched, 5 * time.Minute, 5 * time.Minute}
	for _, row := range rows.Cluster() {
		for _, variant := range []string{Break, Twin, Clean} {
			t.Run(fmt.Sprintf("row %d %s", row.Number, variant), func(t *testing.T) {
				t.Parallel()
				judgeTheLength(t, row, variant, least)
			})
		}
	}
}

func judgeTheLength(t *testing.T, row rows.ClusterRow, variant string, l Lengths) {
	f, config := whole(t)
	config.Row, config.Variant, config.EtcdScript = row, variant, "etcd.sh"
	f.out = filepath.Join(config.Dir, "cluster.jsonl")
	f.born = epoch - 26_000_000
	f.containers()
	control(f)
	execute := config.Execute
	config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
		if name != "bash" {
			return execute(ctx, out, said, name, args...)
		}
		// etcd is away for a while: in our trials a stop ended 21 s or more after the last request.
		return f.sleep(ctx, 30*time.Second)
	}
	if err := Record(context.Background(), config, record.Run{ID: "r1", Part: record.PartB, Commit: "c"}, l); err != nil {
		t.Fatal(err)
	}
	// The judge reads the folder of a run. Of that, the client writes this one file.
	dir := t.TempDir()
	lines, err := os.ReadFile(f.out)
	if err == nil {
		err = os.Mkdir(filepath.Join(dir, "b"), 0o755)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "b", "cluster.jsonl"), lines, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The verdict on a row is where a short run is refused. It refuses much else here, since the
	// other files are not there.
	said := clusterverdict.Agree(row.Number, []string{dir}, dir)
	if run := said.Runs[0]; run.LastStart == 0 || len(run.Restarts) != 2 {
		t.Fatalf("the judge read no times: last start %d, restarts %+v", run.LastStart, run.Restarts)
	}
	for _, refusal := range said.Refusals {
		if strings.Contains(refusal, "long enough") || strings.Contains(refusal, "are restarted") {
			t.Error(refusal)
		}
	}
}

// lab/cluster/run.sh asks for the same numbers, and its test holds them.
func TestAFullRunIsNotShorterThanTheJudgeWants(t *testing.T) {
	if Full.First < agree.Watched || Full.AfterAPIServer < 5*time.Minute || Full.AfterKubelet < 5*time.Minute {
		t.Errorf("full lengths %+v", Full)
	}
}
