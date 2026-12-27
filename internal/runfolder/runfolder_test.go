package runfolder

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/tests/v3/robustness/identity"
	"go.etcd.io/etcd/tests/v3/robustness/model"
	"go.etcd.io/etcd/tests/v3/robustness/report"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t testing.TB, path, text string) {
	t.Helper()
	check(t, os.WriteFile(path, []byte(text), 0o600))
}

// good writes a folder of run "id1" that reads without a problem. Its files have no lines.
func good(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"a", "b"} {
		check(t, os.MkdirAll(filepath.Join(dir, sub), 0o700))
	}
	put(t, filepath.Join(dir, "want.json"), `{"row":1,"variant":"twin","run":"id1"}`)
	for _, n := range []string{"1", "2"} {
		put(t, filepath.Join(dir, "b", "apiserver-"+n+".log"), "run id1\ntext\n")
	}
	setting := &record.Setting{Flag: record.FlagSkipChange, Target: "DELETE:/registry/configmaps/default/ghost"}
	run := func(part, commit string, s *record.Setting) record.Run {
		return record.Run{ID: "id1", Part: part, Commit: commit, Format: record.Format2, Setting: s}
	}
	lines(t, filepath.Join(dir, "a", "minus.jsonl"), record.MinusFile, run("A", "c1", setting))
	lines(t, filepath.Join(dir, "b", "minus.jsonl"), record.MinusFile, run("B", "c2", setting))
	lines(t, filepath.Join(dir, "b", "observation.jsonl"), record.ObservationFile, run("B", "c3", nil))
	lines(t, filepath.Join(dir, "b", "metrics.jsonl"), record.MetricsFile, run("B", "c4", nil))
	saved(t, filepath.Join(dir, "a", "saved"), "id1")
	return dir
}

func lines(t testing.TB, path string, kind record.File, run record.Run) {
	t.Helper()
	file, err := os.Create(path)
	check(t, err)
	defer file.Close()
	w, err := record.NewWriter(file, kind, run)
	check(t, err)
	check(t, w.End())
}

// saved writes the smallest run of etcd: one client puts one key and another watches it.
func saved(t testing.TB, dir, id string) {
	t.Helper()
	const key = "/registry/configmaps/default/keep"
	h := model.NewAppendableHistory(identity.NewIDProvider())
	h.AppendPut(key, "v1", 1, 2, &clientv3.PutResponse{Header: &pb.ResponseHeader{Revision: 2}}, nil)
	writer := report.ClientReport{ClientID: 1, KeyValue: h.History.Operations()}
	stored := []model.EtcdRequest{writer.KeyValue[0].Input.(model.EtcdRequest)}
	watch := model.WatchRequest{Key: "/registry/", WithPrefix: true, Revision: 1}
	var got []model.WatchEvent
	for _, e := range model.NewReplay(stored).EventsForWatch(watch) {
		got = append(got, model.WatchEvent{PersistedEvent: e})
	}
	response := model.WatchResponse{Revision: 2, Time: time.Second, Events: got}
	watcher := report.ClientReport{ClientID: 2,
		Watch: []model.WatchOperation{{Request: watch, Responses: []model.WatchResponse{response}}}}
	reports := []report.ClientReport{writer, watcher}
	result, err := storejudge.Judge(reports, stored)
	check(t, err)
	run := storejudge.Run{ID: id, Part: "A", Commit: "c5"}
	check(t, storejudge.Save(dir, run, reports, stored, result))
}

var known = []int{1, 7}

func wantCommits() []From {
	return []From{{"a/minus.jsonl", "c1"}, {"b/minus.jsonl", "c2"}, {"b/observation.jsonl", "c3"},
		{"b/metrics.jsonl", "c4"}, {"a/saved", "c5"}}
}

func TestAWholeFolderIsRead(t *testing.T) {
	t.Parallel()
	dir := good(t)
	f := Read(dir, known)
	if len(f.Problems) > 0 {
		t.Fatal(f.Problems)
	}
	if f.Dir != dir || f.RowNumber != 1 || f.Variant != fired.Twin || f.ID != "id1" {
		t.Errorf("got %q, row %d, %q, run %q", f.Dir, f.RowNumber, f.Variant, f.ID)
	}
	if f.LogA.Run.Commit != "c1" || f.LogB.Run.Commit != "c2" || f.Observation.Run.Commit != "c3" ||
		f.Metrics.Run.Commit != "c4" || f.Saved.Name == "" {
		t.Errorf("a file is not where it belongs: %+v", f)
	}
	if !slices.Equal(f.Commits, wantCommits()) {
		t.Errorf("commits %v", f.Commits)
	}
}

func zip(t testing.TB, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	check(t, err)
	out, err := os.Create(path + ".gz")
	check(t, err)
	defer out.Close()
	w := gzip.NewWriter(out)
	_, err = w.Write(data)
	check(t, err)
	check(t, w.Close())
	check(t, os.Remove(path))
}

func TestZippedFilesAreRead(t *testing.T) {
	t.Parallel()
	dir := good(t)
	for _, name := range []string{"a/minus.jsonl", "b/minus.jsonl", "b/observation.jsonl", "b/metrics.jsonl",
		"b/apiserver-1.log", "b/apiserver-2.log", "a/saved/requests.jsonl", "a/saved/result.json"} {
		zip(t, filepath.Join(dir, name))
	}
	if f := Read(dir, known); len(f.Problems) > 0 || !slices.Equal(f.Commits, wantCommits()) {
		t.Errorf("%q, commits %v", f.Problems, f.Commits)
	}
}

// TMPDIR is left as it was: the copy that is judged is gone after reading.
func TestNoCopyOfTheSavedRunIsLeft(t *testing.T) {
	dir := good(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	Read(dir, known)
	if left, err := os.ReadDir(tmp); err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
	t.Setenv("TMPDIR", filepath.Join(tmp, "gone"))
	if f := Read(dir, known); len(f.Problems) != 1 || !strings.HasPrefix(f.Problems[0], "a/saved: ") {
		t.Errorf("no place for the copy: %q", f.Problems)
	}
}

// refused wants each of want in one of the problems, in this order, and no other problem.
func refused(t *testing.T, f *Folder, want ...string) {
	t.Helper()
	ok := len(f.Problems) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = strings.Contains(f.Problems[i], want[i])
	}
	if !ok {
		t.Errorf("want %q, got %q", want, f.Problems)
	}
}

func TestWant(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		row  int
		want []string
	}{
		"another known row": {`{"row":7,"variant":"break","run":"id1"}`, 7, nil},
		"clean":             {`{"row":1,"variant":"clean","run":"id1"}`, 1, nil},
		"unknown row":       {`{"row":2,"variant":"break","run":"id1"}`, 0, []string{"want.json: unknown row 2"}},
		"unknown variant":   {`{"row":1,"variant":"bad","run":"id1"}`, 1, []string{`unknown variant "bad"`}},
		"no run ID":         {`{"row":1,"variant":"break"}`, 1, []string{"want.json: no run ID"}},
		"unknown field":     {`{"row":1,"variant":"break","run":"id1","x":1}`, 1, []string{`unknown field "x"`}},
		"field twice": {`{"row":1,"variant":"break","run":"a","run":"id1"}`, 1,
			[]string{`want.json: field "run" twice`}},
		"not JSON": {"break", 0, []string{"want.json: invalid"}},
		"a list":   {`[1]`, 0, []string{"want.json: "}},
		"null":     {`null`, 0, []string{"want.json: not an object"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := good(t)
			put(t, filepath.Join(dir, "want.json"), c.text)
			f := Read(dir, known)
			refused(t, f, c.want...)
			if f.RowNumber != c.row {
				t.Errorf("row %d, want %d", f.RowNumber, c.row)
			}
		})
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	remove := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { check(t, os.RemoveAll(filepath.Join(dir, name))) }
	}
	text := func(name, content string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { put(t, filepath.Join(dir, name), content) }
	}
	for name, c := range map[string]struct {
		damage func(*testing.T, string)
		want   []string
	}{
		"no want.json": {remove("want.json"), []string{"want.json: open"}},
		"no log of A":  {remove("a/minus.jsonl"), []string{"a/minus.jsonl: the file is missing"}},
		"no observation": {remove("b/observation.jsonl"),
			[]string{"b/observation.jsonl: the file is missing"}},
		"empty metrics":    {text("b/metrics.jsonl", ""), []string{"b/metrics.jsonl: "}},
		"plain and zipped": {text("b/metrics.jsonl.gz", "x"), []string{"both plain and as .gz"}},
		"no saved run":     {remove("a/saved"), []string{"a/saved: "}},
		"a broken result":  {text("a/saved/result.json", "x"), []string{"a/saved: "}},
		"saved twice":      {text("a/saved/result.json.gz", "x"), []string{"a/saved: "}},
		"no first log":     {remove("b/apiserver-1.log"), []string{"b/apiserver-1.log: the file is missing"}},
		"part B is part A": {func(t *testing.T, dir string) {
			lines(t, filepath.Join(dir, "b/metrics.jsonl"), record.MetricsFile,
				record.Run{ID: "id1", Part: "A", Commit: "c4", Format: record.Format2})
		}, []string{"b/metrics.jsonl: it is of part A, not of part B"}},
		"both logs are looked at": {func(t *testing.T, dir string) {
			remove("b/apiserver-1.log")(t, dir)
			text("b/apiserver-2.log", "text\n")(t, dir)
		}, []string{"b/apiserver-1.log: ", "b/apiserver-2.log: the first line is not"}},
		"another ID": {text("b/apiserver-2.log", "run id2\n"),
			[]string{`run IDs differ: want.json has "id1", b/apiserver-2.log has "id2"`}},
		"another ID in a file of package record": {func(t *testing.T, dir string) {
			lines(t, filepath.Join(dir, "b/metrics.jsonl"), record.MetricsFile,
				record.Run{ID: "id2", Part: "B", Commit: "c4", Format: record.Format2})
		}, []string{`run IDs differ: want.json has "id1", b/metrics.jsonl has "id2"`}},
		"another ID in the saved run": {func(t *testing.T, dir string) {
			remove("a/saved")(t, dir)
			saved(t, filepath.Join(dir, "a", "saved"), "id2")
		}, []string{`run IDs differ: want.json has "id1", a/saved has "id2"`}},
		// Without an ID in want.json there is nothing to compare the files with.
		"no ID to compare": {text("want.json", `{"row":1,"variant":"twin","run":""}`),
			[]string{"no run ID"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := good(t)
			c.damage(t, dir)
			refused(t, Read(dir, known), c.want...)
		})
	}
}

// The copy that is judged is gone when the error is read, so it names the folder of the run.
func TestErrorAboutTheSavedRunNamesItsFolder(t *testing.T) {
	t.Parallel()
	dir := good(t)
	check(t, os.Remove(filepath.Join(dir, "a", "saved", "requests.jsonl")))
	want := filepath.Join(dir, "a", "saved")
	if f := Read(dir, known); len(f.Problems) != 1 || !strings.Contains(f.Problems[0], want) {
		t.Errorf("want %q in %q", want, f.Problems)
	}
}

// RowOf reads want.json alone and takes a row under the same rules as Read.
func TestRowOf(t *testing.T) {
	dir := t.TempDir()
	for text, want := range map[string]int{`{"row":2,"variant":"twin","run":"x"}`: 2, `{"row":10}`: 0, `{`: 0} {
		if err := os.WriteFile(filepath.Join(dir, "want.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := RowOf(dir, []int{1, 2}); got != want {
			t.Errorf("%s: row %d, want %d", text, got, want)
		}
	}
}

// What run A saved is judged only when want.json and the log of run A tell of one row. A folder of
// another row could otherwise have what etcd's validator found printed as if it were of row 1. A run
// with no flag is one of row 7, or a clean run.
func TestSavedOfAnotherRowIsNotJudged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		want, flag string
		row        int
		judged     bool
	}{
		"the row of the log":    {`{"row":1,"variant":"twin","run":"id1"}`, record.FlagSkipChange, 1, true},
		"another row":           {`{"row":2,"variant":"twin","run":"id1"}`, record.FlagSkipChange, 2, false},
		"the row twice":         {`{"row":2,"variant":"twin","run":"id1","row":1}`, record.FlagSkipChange, 0, false},
		"twice in other case":   {`{"row":2,"variant":"twin","run":"id1","Row":1}`, record.FlagSkipChange, 0, false},
		"a break with no flag":  {`{"row":1,"variant":"break","run":"id1"}`, "", 1, false},
		"a twin with no flag":   {`{"row":1,"variant":"twin","run":"id1"}`, "", 1, false},
		"a clean run":           {`{"row":1,"variant":"clean","run":"id1"}`, "", 1, true},
		"clean, with a flag":    {`{"row":1,"variant":"clean","run":"id1"}`, record.FlagSwapChange, 1, false},
		"row 7, which has none": {`{"row":7,"variant":"break","run":"id1"}`, "", 7, true},
	} {
		dir := good(t)
		put(t, filepath.Join(dir, "want.json"), c.want)
		lines(t, filepath.Join(dir, "a", "minus.jsonl"), record.MinusFile,
			record.Run{ID: "id1", Part: "A", Commit: "c1", Format: record.Format2, Setting: &record.Setting{Flag: c.flag}})
		f := Read(dir, []int{1, 2, 7})
		if judged := f.Saved.Name != ""; f.RowNumber != c.row || judged != c.judged {
			t.Errorf("%s: row %d, want %d, judged %v, want %v: %q", name, f.RowNumber, c.row, judged, c.judged, f.Problems)
		}
	}
}

// Without the observation nobody knows whether etcd was stopped, so a run that calls itself clean may be
// a break of row 7.
func TestSavedIsNotJudgedWithoutTheObservation(t *testing.T) {
	t.Parallel()
	dir := good(t)
	put(t, filepath.Join(dir, "want.json"), `{"row":1,"variant":"clean","run":"id1"}`)
	lines(t, filepath.Join(dir, "a", "minus.jsonl"), record.MinusFile,
		record.Run{ID: "id1", Part: "A", Commit: "c1", Format: record.Format2, Setting: &record.Setting{}})
	if f := Read(dir, []int{1}); f.Saved.Name == "" {
		t.Fatalf("the whole folder is not judged: %q", f.Problems)
	}
	if err := os.Remove(filepath.Join(dir, "b", "observation.jsonl")); err != nil {
		t.Fatal(err)
	}
	if f := Read(dir, []int{1}); f.Saved.Name != "" {
		t.Errorf("judged without the observation: %q", f.Problems)
	}
}

// A folder with files of two runs is refused in the end. What run A saved may be of a row whose answers
// must not be shown, so nothing is judged before the run IDs are compared.
func TestSavedOfTwoRunsIsNotJudged(t *testing.T) {
	t.Parallel()
	for name, mix := range map[string]func(t *testing.T, dir string){
		"the metrics are of another run": func(t *testing.T, dir string) {
			lines(t, filepath.Join(dir, "b", "metrics.jsonl"), record.MetricsFile, record.Run{ID: "id2", Part: "B", Commit: "c1", Format: record.Format2})
		},
		"what run A saved is of another run": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "a", "saved")); err != nil {
				t.Fatal(err)
			}
			saved(t, filepath.Join(dir, "a", "saved"), "id2")
		},
	} {
		dir := good(t)
		if f := Read(dir, []int{1}); f.Saved.Name == "" || len(f.Problems) != 0 {
			t.Fatalf("the whole folder is not judged: %q", f.Problems)
		}
		mix(t, dir)
		f := Read(dir, []int{1})
		if f.Saved.Name != "" {
			t.Errorf("%s: judged all the same", name)
		}
		refused(t, f, "run IDs differ")
	}
}
