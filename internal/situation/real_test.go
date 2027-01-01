package situation

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The logs of real runs of row 4, cut down as testdata/row4/README.md says. They hold what a made up
// log can only guess: how an API server, a kubelet and minus write these lines.

// readCut reads the three files of one variant.
func readCut(t *testing.T, variant fired.Variant) Files {
	t.Helper()
	dir := filepath.Join("testdata", "row4", string(variant))
	var f Files
	var errLog, errAudit, errCluster error
	f.Log, errLog = record.ReadLog(filepath.Join(dir, "minus.jsonl"))
	f.Audit, errAudit = record.ReadAudit(filepath.Join(dir, "audit.jsonl"))
	f.Cluster, errCluster = record.ReadCluster(filepath.Join(dir, "cluster.jsonl"))
	if errLog != nil || errAudit != nil || errCluster != nil {
		t.Fatal(errLog, errAudit, errCluster)
	}
	addEnd(&f)
	return f
}

// addEnd adds our last write, the ConfigMap end, to all three logs. These runs were made before our
// client wrote it, so it is the one part of these files that is made up.
func addEnd(f *Files) {
	w := &world{Files: *f, stream: 1_000_000}
	// Ten seconds after our last request, in the seconds of at(). And a last line of minus after it.
	t := float64(endOfRun(f.Cluster)-at(0))/1e6 + 10
	w.ours(verbCreate, endMap, 1_000_000, t)
	w.call(putOp, object{"leases", "node"}, 1_000_001, t+1, t+2)
	*f = w.Files
}

// released is what fired reports of the watch that got ghost. fired itself needs the whole watch,
// which is not kept.
func released(f Files) fired.Report {
	var report fired.Report
	for _, m := range f.Log.Messages() {
		if m.WatchResponse != nil {
			report.Got = append(report.Got, fired.Got{Stream: m.Stream, Watch: m.Watch, T: m.TOut})
		}
	}
	return report
}

func TestTheRealRunsOfRow4(t *testing.T) {
	for _, variant := range variants {
		f := readCut(t, variant)
		list, err := Check(f, rowOf(4), variant, released(f))
		if err != nil || len(list) != 13 {
			t.Errorf("%s: %d writes, %v", variant, len(list), err)
		}
		ghost := slices.IndexFunc(f.Audit, func(e record.AuditEvent) bool { return e.Verb == verbWatch && e.Name == "ghost" })
		// Without the node's watch the run is refused: the rule is looked at.
		f.Audit = slices.Delete(f.Audit, ghost, ghost+1)
		_, err = Check(f, rowOf(4), variant, released(f))
		refusedWith(t, err, "no such watch of a node")
	}
}

// On real logs the room is small: a clock of minus that is 120 ms off has every run refused.
func TestTheRealRunsWithAClockThatIsOff(t *testing.T) {
	for _, variant := range variants {
		for _, by := range []int64{120_000, -120_000} {
			f := readCut(t, variant)
			report := released(f)
			shiftMinus(&f, by)
			_, err := Check(f, rowOf(4), variant, report)
			refusedWith(t, err, "a create always has a write of its own: the create of pods keep")
		}
	}
}
