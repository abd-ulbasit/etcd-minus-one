package runfolder

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const wantOfCluster = `{"row":1,"variant":"twin","run":"id1","cluster":true,"network":"172.18.0.0/16",` +
	`"kubernetes":"v1.37.0","etcd":"3.6.0"}`

// goodClusterFolder is the good folder of run "id1" with the files of a cluster run instead.
func goodClusterFolder(t testing.TB) string {
	t.Helper()
	dir := good(t)
	put(t, filepath.Join(dir, "want.json"), wantOfCluster)
	check(t, os.Remove(filepath.Join(dir, "b", "observation.jsonl")))
	row, err := rows.ClusterByNumber(1)
	check(t, err)
	run := func(part, commit string, s *record.Setting) record.Run {
		return record.Run{ID: "id1", Part: part, Commit: commit, Format: record.Format2, Setting: s}
	}
	setting := &record.Setting{Flag: row.Flag, Target: row.Target, After: row.After}
	lines(t, filepath.Join(dir, "a", "minus.jsonl"), record.MinusFile, run("A", "c1", setting))
	lines(t, filepath.Join(dir, "b", "cluster.jsonl"), record.ClusterFile, run("B", "c6", nil))
	lines(t, filepath.Join(dir, "b", "alerts.jsonl"), record.AlertsFile, run("B", "c7", nil))
	put(t, filepath.Join(dir, "b", "audit.jsonl"), `{"stage":"ResponseComplete","verb":"watch",`+
		`"requestURI":"/x","user":{"username":"u"},"objectRef":{"resource":"pods"},"responseStatus":{"code":200},`+
		`"requestReceivedTimestamp":"2026-12-23T13:00:00.000000Z","stageTimestamp":"2026-12-23T13:00:01.000000Z"}`+"\n")
	return dir
}

func TestAClusterFolderIsRead(t *testing.T) {
	t.Parallel()
	dir := goodClusterFolder(t)
	c := ReadCluster(dir, known)
	if len(c.Problems) > 0 {
		t.Fatal(c.Problems)
	}
	if !IsCluster(dir) || c.Network != "172.18.0.0/16" || c.RowNumber != 1 || c.Saved.Name == "" ||
		c.Kubernetes != "v1.37.0" || c.Etcd != "3.6.0" || c.Lines.Run.Commit != "c6" || c.Alerts.Run.Commit != "c7" || len(c.Audit) != 1 || len(c.Commits) != 6 {
		t.Errorf("got %+v", c)
	}
}

func TestClusterWant(t *testing.T) {
	t.Parallel()
	dir := goodClusterFolder(t)
	for want, words := range map[string]string{
		`{"row":1,"variant":"twin","run":"id1","network":"172.18.0.0/16"}`:                             `"cluster": true, found ""`,
		`{"row":1,"variant":"twin","run":"id1","cluster":false,"network":"172.18.0.0/16"}`:             `found "false"`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true}`:                                        `network of kind, found ""`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"network":"fd00::/64"}`:                  `found "fd00::/64"`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"network":"10.0.0.1"}`:                   `found "10.0.0.1"`,
		`{"row":1,"variant":"twin","run":"id1","Cluster":true,"network":"10.0.0.0/16"}`:                `unknown field "Cluster"`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"cluster":true,"network":"10.0.0.0/16"}`: `"cluster" twice`,
		`{"row":1,`: "want.json: unexpected end",
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"etcd":"3.6.0"}`:                  `version of Kubernetes, found ""`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"kubernetes":"v1.37.0"}`:          `version of etcd as three numbers, like 3.7.0: found ""`,
		`{"row":1,"variant":"twin","run":"id1","cluster":true,"kubernetes":"v1.37.0","etcd":3}`: `version of etcd as three numbers, like 3.7.0: found ""`,
	} {
		put(t, filepath.Join(dir, "want.json"), want)
		says(t, ReadCluster(dir, known).Folder, words)
	}
}

// Only want.json says the version of etcd, so it has to look like one.
func TestTheShapeOfTheVersionOfEtcd(t *testing.T) {
	t.Parallel()
	dir := goodClusterFolder(t)
	for version, fits := range map[string]bool{"3.7.0": true, "3.10.12": true, "latest": false, "?": false,
		"v3.7.0": false, "3.7": false, "3.7.0.1": false, "3.7.0-rc.1": false, " 3.7.0": false, "3.7.0 ": false} {
		put(t, filepath.Join(dir, "want.json"), strings.Replace(wantOfCluster, `"3.6.0"`, `"`+version+`"`, 1))
		c := ReadCluster(dir, known)
		refused := `want.json: rule: a cluster run names the version of etcd as three numbers, like 3.7.0: found "` +
			version + `"`
		if fits && len(c.Problems) > 0 || !fits && !slices.Equal(c.Problems, []string{refused}) {
			t.Errorf("%q: %q", version, c.Problems)
		}
	}
}

func TestIsCluster(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if IsCluster(dir) {
		t.Error("no want.json")
	}
	for want, is := range map[string]bool{`{"row":1}`: false, `{`: false, `[]`: false,
		`{"cluster":true}`: true, `{"cluster":false}`: true, `{"CLUSTER":1}`: true} {
		put(t, filepath.Join(dir, "want.json"), want)
		if IsCluster(dir) != is {
			t.Errorf("%s: got %v", want, !is)
		}
	}
}

// A folder of one API server says cluster nowhere, and a cluster folder is none of milestone 2.
func TestTheTwoKindsOfFolderAreNotTaken(t *testing.T) {
	t.Parallel()
	says(t, ReadCluster(good(t), known).Folder, `"cluster": true`, "b/cluster.jsonl: the file is missing")
	says(t, Read(goodClusterFolder(t), known), `unknown field "cluster"`)
}

func TestClusterFilesThatAreMissing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"a/minus.jsonl", "b/minus.jsonl", "b/cluster.jsonl", "b/audit.jsonl",
		"b/metrics.jsonl", "b/alerts.jsonl", "b/apiserver-1.log", "b/apiserver-2.log"} {
		dir := goodClusterFolder(t)
		check(t, os.Remove(filepath.Join(dir, name)))
		says(t, ReadCluster(dir, known).Folder, name+": ")
	}
}

// What run A saved is only judged when nothing speaks against it: judging it prints its answers.
func TestSavedOfAClusterRun(t *testing.T) {
	t.Parallel()
	read := func(edit func(dir string)) bool {
		dir := goodClusterFolder(t)
		edit(dir)
		return ReadCluster(dir, known).Saved.Name != ""
	}
	minus := func(flag string) func(string) {
		return func(dir string) {
			lines(t, filepath.Join(dir, "a", "minus.jsonl"), record.MinusFile, record.Run{ID: "id1",
				Part: "A", Commit: "c1", Format: record.Format2, Setting: &record.Setting{Flag: flag}})
		}
	}
	variant := func(v string) func(string) {
		return func(dir string) {
			minus("")(dir)
			put(t, filepath.Join(dir, "want.json"), `{"row":1,"variant":"`+v+`","run":"id1","cluster":true,`+
				`"network":"172.18.0.0/16"}`)
		}
	}
	for name, c := range map[string]struct {
		edit func(string)
		read bool
	}{
		"as it is":                {func(string) {}, true},
		"another flag":            {minus(record.FlagStaleRead), false},
		"no flag in a twin":       {minus(""), false},
		"no flag in a clean run":  {variant("clean"), true},
		"no log of run A":         {func(d string) { check(t, os.Remove(filepath.Join(d, "a", "minus.jsonl"))) }, false},
		"a row that is not known": {func(d string) { put(t, filepath.Join(d, "want.json"), `{"row":9}`) }, false},
		"a file of another run": {func(d string) {
			lines(t, filepath.Join(d, "b", "alerts.jsonl"), record.AlertsFile,
				record.Run{ID: "id2", Part: "B", Commit: "c7", Format: record.Format2})
		}, false},
	} {
		if got := read(c.edit); got != c.read {
			t.Errorf("%s: saved was read %v", name, got)
		}
	}
}

// says wants each of the words in some problem of the folder.
func says(t *testing.T, f *Folder, want ...string) {
	t.Helper()
	all := strings.Join(f.Problems, "\n")
	for _, words := range want {
		if !strings.Contains(all, words) {
			t.Errorf("want %q, got %q", words, f.Problems)
		}
	}
}
