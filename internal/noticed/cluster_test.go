package noticed

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func request(seconds int, op, resource, name string) record.Request {
	return record.Request{Start: at(seconds), End: at(seconds + 1), Op: op, Resource: resource, Name: name}
}

func restartOf(what string, seconds int) record.Step {
	return record.Step{What: what, Start: at(seconds), Ready: at(seconds + 20)}
}

// goodCluster is the cluster.jsonl of the tests: keep at -50s, the first request of the row at 0,
// the restart of the API server at 1200 and of the kubelet at 1500.
func goodCluster() record.Cluster {
	return record.Cluster{Run: record.Run{ID: runID}, Lines: []record.ClusterLine{
		request(-50, record.OpCreate, record.ResourcePods, "keep"),
		request(0, record.OpCreate, record.ResourceConfigMaps, "ghost"),
		request(2, record.OpCreate, record.ResourcePods, "reader"),
		restartOf(record.StepAPIServer, 1200),
		restartOf(record.StepKubelet, 1500),
		record.Round{Start: at(1495), End: at(1500)},
	}}
}

func clusterSignals(t *testing.T, c record.Cluster, log string) (Raised, error) {
	t.Helper()
	return ClusterSignals(runID, c, metrics(sample(10, "a_total", "1")), strings.NewReader(log), heardAll())
}

func TestClusterSignals(t *testing.T) {
	log := "run r1\n" + before + header("W", 5, "1") + "a.go:1] x\n" + after
	got, err := clusterSignals(t, goodCluster(), log)
	if err != nil {
		t.Fatal(err)
	}
	want := Set{{Kind: Metric, Name: "a_total"}: true, {Kind: LogLine, Name: "W a.go:#] x"}: true}
	if !reflect.DeepEqual(got.Signals, want) || !got.Alerts.Answered {
		t.Fatalf("got %+v", got)
	}
}

// The end of the run is the end of its latest round, wherever that stands in the file. The alerts
// file does not say it: its last reading may be long before.
func TestEndOfTheRun(t *testing.T) {
	c := goodCluster()
	got, err := clusterSignals(t, c, "run r1\n"+before+after)
	if err != nil || got.Alerts.LaterGap || !got.Alerts.HeardLater {
		t.Fatalf("got %+v, %v", got.Alerts, err)
	}
	c.Lines = append([]record.ClusterLine{record.Round{Start: at(1795), End: at(1800)}}, c.Lines...)
	got, err = clusterSignals(t, c, "run r1\n"+before+after)
	want := "no reading for more than 45s, from 5m0s after the restart of the API server"
	if err != nil || got.Alerts.LaterWhy != want || !got.Alerts.Answered {
		t.Fatalf("got %+v, %v", got.Alerts, err)
	}
}

// The window is from the first request of the row, which the create of keep is not, to the restart
// of the API server, which the restart of the kubelet is not.
func TestClusterWindow(t *testing.T) {
	c := goodCluster()
	slices.Reverse(c.Lines) // the earliest request, not the first line
	w, err := clusterWindow(c)
	if err != nil || w != (Window{Change: "first request", From: at(0), To: at(1200)}) {
		t.Fatalf("got %+v, %v", w, err)
	}
	// Only keep's create is set up. Another request about it would be the row's.
	c.Lines = append(c.Lines, request(-5, record.OpUpdate, record.ResourcePods, "keep"))
	if w, err = clusterWindow(c); err != nil || w.From != at(-5) {
		t.Fatalf("got %+v, %v", w, err)
	}
}

func TestClusterWindowRefused(t *testing.T) {
	keep := request(-50, record.OpCreate, record.ResourcePods, "keep")
	ours := request(0, record.OpCreate, record.ResourceConfigMaps, "ghost")
	api := restartOf(record.StepAPIServer, 1200)
	for want, lines := range map[string][]record.ClusterLine{
		"no request of the row":                      {keep, api},
		"0 restarts of the API server":               {ours, restartOf(record.StepKubelet, 1500)},
		"2 restarts of the API server":               {ours, api, restartOf(record.StepAPIServer, 1300)},
		"the restart is not after the first request": {restartOf(record.StepAPIServer, 0), ours},
	} {
		c := record.Cluster{Run: record.Run{ID: runID}, Lines: lines}
		if _, err := clusterSignals(t, c, before+after); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

// prefixed is a log as the container runtime keeps it in its files.
func prefixed(log string) string {
	var b strings.Builder
	for line := range strings.Lines(log) {
		b.WriteString("2026-12-23T13:00:00.000000000Z stderr F " + line)
	}
	return b.String()
}

func TestClusterFilesRefused(t *testing.T) {
	warning := before + header("W", 5, "1") + "a.go:1] x\n" + after
	if _, err := clusterSignals(t, goodCluster(), "run r1\n"+prefixed(warning)); err == nil ||
		!strings.Contains(err.Error(), "no log line with a klog header") {
		t.Errorf("a log with the runtime's prefix: got %v", err)
	}
	other := goodCluster()
	other.Run.ID = "r2"
	if _, err := clusterSignals(t, other, warning); err == nil || !strings.Contains(err.Error(), "cluster.jsonl is of run r2") {
		t.Errorf("cluster.jsonl of another run: got %v", err)
	}
	alerts := heardAll()
	alerts.Run.ID = "r3"
	_, err := ClusterSignals(runID, goodCluster(), metrics(), strings.NewReader(warning), alerts)
	if err == nil || !strings.Contains(err.Error(), "alerts.jsonl is of run r3") {
		t.Errorf("alerts.jsonl of another run: got %v", err)
	}
}
