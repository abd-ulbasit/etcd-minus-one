package storejudge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.etcd.io/etcd/tests/v3/robustness/model"
)

var testRun = Run{ID: "0123abcd", Part: "A", Commit: "unknown"}

// saved judges a damaged history and saves it in a new folder.
func saved(t *testing.T, damage func(*run)) (string, Result) {
	t.Helper()
	r := history()
	damage(r)
	result, err := Judge(r.reports(), r.stored)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := Save(dir, testRun, r.reports(), r.stored, result); err != nil {
		t.Fatal(err)
	}
	return dir, result
}

func TestEveryVerdictIsTheSameAfterSavingAndLoading(t *testing.T) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, before := saved(t, c.damage)
			loaded, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Run != testRun || loaded.Name != before.Name {
				t.Fatalf("got run %+v name %q", loaded.Run, loaded.Name)
			}
			after, err := Judge(loaded.Reports, loaded.Requests)
			if err != nil || after != before || after != c.want {
				t.Fatalf("want %+v, got %+v, %v", c.want, after, err)
			}
			if again, err := JudgeSaved(dir); err != nil || again != before {
				t.Fatalf("judging the folder again: %+v, %v", again, err)
			}
		})
	}
}

func TestSaveRefuses(t *testing.T) {
	r := history()
	pass := Result{Passed, Passed, Passed, Passed, "pass"}
	used := t.TempDir()
	if err := os.WriteFile(filepath.Join(used, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := func() string { return filepath.Join(t.TempDir(), "out") }
	for name, c := range map[string]struct {
		dir    string
		run    Run
		result Result
		want   string
	}{
		"a folder with files": {used, testRun, pass, "not empty"},
		"no run ID":           {fresh(), Run{Part: "A", Commit: "c"}, pass, "run"},
		"no commit":           {fresh(), Run{ID: "1", Part: "A"}, pass, "commit"},
		"another part":        {fresh(), Run{ID: "1", Part: "B", Commit: "c"}, pass, "part"},
		"another verdict":     {fresh(), testRun, watchFailed("Reliable"), "differently"},
	} {
		if err := Save(c.dir, c.run, r.reports(), r.stored, c.result); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error with %q, got %v", name, c.want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(used, "mine")); err != nil {
		t.Errorf("a file that was there before is gone: %v", err)
	}
}

func TestLoadRefuses(t *testing.T) {
	const good = `{"run":"1","part":"A","commit":"c","name":"pass"}`
	write := func(name, text string) func(string) error {
		return func(dir string) error { return os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600) }
	}
	remove := func(name string) func(string) error {
		return func(dir string) error { return os.RemoveAll(filepath.Join(dir, name)) }
	}
	for name, damage := range map[string]func(string) error{
		"no result":         remove("result.json"),
		"no requests":       remove("requests.jsonl"),
		"no clients folder": remove("clients"),
		"no client in it": func(dir string) error {
			if err := os.RemoveAll(filepath.Join(dir, "clients")); err != nil {
				return err
			}
			return os.Mkdir(filepath.Join(dir, "clients"), 0o700)
		},
		"broken client file":   write("clients/client-1/operations.json", "{"),
		"cut requests":         write("requests.jsonl", `{"Type":"txn"`),
		"unknown in requests":  write("requests.jsonl", `{"Surprise":1}`),
		"empty request":        write("requests.jsonl", "{}\n"),
		"null request":         write("requests.jsonl", "null\n"),
		"request with no body": write("requests.jsonl", `{"Type":"txn"}`),
		"client with no body":  write("clients/client-1/operations.json", `{"Input":{"Type":"range"}}`),
		"result not JSON":      write("result.json", "pass"),
		"unknown in result":    write("result.json", `{"run":"1","part":"A","commit":"c","name":"pass","x":1}`),
		"two results":          write("result.json", good+good),
		"no name":              write("result.json", `{"run":"1","part":"A","commit":"c"}`),
		"result of other part": write("result.json", `{"run":"1","part":"B","commit":"c","name":"pass"}`),
	} {
		dir, _ := saved(t, func(*run) {})
		if err := damage(dir); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(dir); err == nil {
			t.Errorf("%s: want an error, loaded %+v", name, got)
		}
		if _, err := JudgeSaved(dir); err == nil {
			t.Errorf("%s: judging again wants an error", name)
		}
	}
}

func TestJudgeSavedRefusesAnotherName(t *testing.T) {
	dir, _ := saved(t, drop(2))
	other := `{"run":"0123abcd","part":"A","commit":"unknown","name":"pass"}`
	if err := os.WriteFile(filepath.Join(dir, "result.json"), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := JudgeSaved(dir); err == nil {
		t.Fatalf("want an error, got %+v", got)
	}
}

// readBack is given more than the folder holds, in ways that leave the verdict as it was.
func TestReadBackWantsEverything(t *testing.T) {
	pass := Result{Passed, Passed, Passed, Passed, "pass"}
	dir, _ := saved(t, func(*run) {})
	for name, more := range map[string]func(*run){
		"one operation": func(r *run) {
			later := r.writer.KeyValue[5]
			later.Call, later.Return = 20, 21
			r.writer.KeyValue = append(r.writer.KeyValue, later)
		},
		"one stored request": func(r *run) { // a transaction that does nothing
			r.stored = append(r.stored, model.EtcdRequest{Type: model.Txn, Txn: &model.TxnRequest{}})
		},
		"one watch response": func(r *run) {
			again := model.WatchResponse{Revision: 5, IsProgressNotify: true}
			r.watcher.Watch[0].Responses = append(r.watcher.Watch[0].Responses, again)
		},
	} {
		r := history()
		if err := readBack(dir, r.reports(), r.stored, pass); err != nil {
			t.Fatalf("the folder as saved: %v", err)
		}
		more(r)
		if got, err := Judge(r.reports(), r.stored); err != nil || got != pass {
			t.Fatalf("%s more: want the verdict unchanged, got %+v, %v", name, got, err)
		}
		if err := readBack(dir, r.reports(), r.stored, pass); err == nil || !strings.Contains(err.Error(), "differs") {
			t.Errorf("%s more: want an error that the folder differs, got %v", name, err)
		}
	}
}

// etcd's writer keeps one folder per client ID, so the second report with an ID replaces the first. The
// verdict stays the same, and only comparing what was read back shows that something is gone.
func TestSaveRefusesAFolderThatLostSomething(t *testing.T) {
	pass := Result{Passed, Passed, Passed, Passed, "pass"}
	r := history()
	twice := append(r.reports(), r.watcher)
	if got, err := Judge(twice, r.stored); err != nil || got != pass {
		t.Fatalf("want a pass before saving, got %+v, %v", got, err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	err := Save(dir, testRun, twice, r.stored, pass)
	if err == nil || !strings.Contains(err.Error(), "read back") {
		t.Fatalf("want an error that the folder reads back differently, got %v", err)
	}
	if got, err := JudgeSaved(dir); err == nil {
		t.Errorf("a folder that Save refused must not be judged, got %+v", got)
	}
}

// FuzzLoadAndJudge: whatever is in a folder, loading and judging it must not panic, and a folder that is
// accepted can be saved and loaded again. To fuzz it:
//
//	go test ./internal/storejudge -run '^$' -fuzz FuzzLoadAndJudge -fuzztime 150s -fuzzminimizetime 1x
//
// Without -fuzzminimizetime 1x Go spends the time shrinking inputs and tries very few, so report the
// number of execs, not the seconds.
func FuzzLoadAndJudge(f *testing.F) {
	files := []string{"result.json", "requests.jsonl", "clients/client-1/operations.json", "clients/client-2/watch.json"}
	for _, damage := range []func(*run){func(*run) {}, drop(2), splitTxn} {
		r := history()
		damage(r)
		result, err := Judge(r.reports(), r.stored)
		if err != nil {
			f.Fatal(err)
		}
		dir := filepath.Join(f.TempDir(), "seed")
		if err := Save(dir, testRun, r.reports(), r.stored, result); err != nil {
			f.Fatal(err)
		}
		var seed [4][]byte
		for i, name := range files {
			if seed[i], err = os.ReadFile(filepath.Join(dir, name)); err != nil {
				f.Fatal(err)
			}
		}
		f.Add(seed[0], seed[1], seed[2], seed[3])
	}
	f.Fuzz(func(t *testing.T, result, requests, operations, watch []byte) {
		dir := t.TempDir()
		for i, text := range [][]byte{result, requests, operations, watch} {
			path := filepath.Join(dir, files[i])
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		loaded, err := Load(dir)
		if err != nil {
			return
		}
		verdict, err := Judge(loaded.Reports, loaded.Requests)
		if err != nil {
			return
		}
		out := filepath.Join(t.TempDir(), "again")
		if err := Save(out, loaded.Run, loaded.Reports, loaded.Requests, verdict); err != nil {
			t.Fatalf("an accepted folder cannot be saved again: %v", err)
		}
	})
}
