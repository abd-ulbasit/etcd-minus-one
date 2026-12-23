package agree

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// want.json is accepted only with exactly row, variant and run, once each and each known.
func FuzzWant(f *testing.F) {
	for _, seed := range []string{`{"row":1,"variant":"break","run":"id1"}`, `{"row":1,"variant":"twin","run":"a","run":"b"}`,
		`{"row":2,"variant":"bad","run":""}`, `{"Row":1,"variant":"clean","run":"x"}`, `[1]`, `{`, `null`, ``} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		path := filepath.Join(t.TempDir(), "want.json")
		check(t, os.WriteFile(path, []byte(text), 0o600))
		read := &files{}
		read.readWant(path)
		if len(read.problems) > 0 {
			return
		}
		var fields map[string]any
		check(t, json.Unmarshal([]byte(text), &fields))
		variants := []fired.Variant{fired.Break, fired.Twin, fired.Clean}
		// Two braces, three names and three values are 8 tokens. A name given twice would make it 10.
		decoder := json.NewDecoder(strings.NewReader(text))
		tokens := 0
		for _, err := decoder.Token(); err == nil; _, err = decoder.Token() {
			tokens++
		}
		if len(fields) != 3 || tokens != 8 || fields["row"] != 1.0 || fields["run"] != read.id || read.id == "" ||
			fields["variant"] != string(read.variant) || !slices.Contains(variants, read.variant) {
			t.Errorf("accepted: %q", text)
		}
	})
}

// One byte of one file of a good folder is changed or the file is cut off there. Never a panic,
// and a run that is not judged always says why.
func FuzzDamagedFolder(f *testing.F) {
	names := []string{"want.json", "a/minus.jsonl", "a/saved/result.json", "a/saved/requests.jsonl",
		"b/minus.jsonl", "b/observation.jsonl", "b/metrics.jsonl", "b/apiserver-1.log", "b/apiserver-2.log"}
	for i := range names {
		f.Add(uint(i), uint(20), byte('x'), false)
		f.Add(uint(i), uint(7), byte(0), true)
	}
	f.Fuzz(func(t *testing.T, file, at uint, with byte, cut bool) {
		dir := good(fired.Break, "id1").write(t)
		path := filepath.Join(dir, names[file%uint(len(names))])
		data, err := os.ReadFile(path)
		check(t, err)
		i := at % uint(len(data))
		if cut {
			data = data[:i]
		} else {
			data[i] = with
		}
		check(t, os.WriteFile(path, data, 0o600))
		run := Judge(dir)
		if !run.judged && len(run.Refusals) == 0 {
			t.Error("not judged and no reason")
		}
		if run.String() == "" {
			t.Error("nothing to print")
		}
	})
}

// A log of the API server is accepted only when its first line, with its end, is "run " and the ID,
// and no later line is "run " and one word.
func FuzzFirstLine(f *testing.F) {
	for _, seed := range []string{"run id1\nI1223 ...\n", "run id1", "run id1\r\n", "run \n", "run\n",
		"text\nrun id1\n", "run id1\nrun id0\n", "run id1\ntext\nrun id0", "run id1\nrun the thing\n",
		"run id1\n" + strings.Repeat("x", maxFirstLine) + "run id0\n",
		"run " + strings.Repeat("1", maxFirstLine) + "\n", ``} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		path := filepath.Join(t.TempDir(), "apiserver.log")
		check(t, os.WriteFile(path, []byte(text), 0o600))
		id, err := readServerLog(path)
		if err != nil {
			return
		}
		first, rest, ended := strings.Cut(text, "\n")
		if id == "" || !ended || first != "run "+id || len(first) >= maxFirstLine {
			t.Errorf("accepted %q with ID %q", text, id)
		}
		for _, line := range strings.Split(rest, "\n") {
			if strings.HasPrefix(line, "run ") && len(strings.Fields(line)) == 2 && len(line) < maxFirstLine {
				t.Errorf("accepted %q with the line %q", text, line)
			}
		}
	})
}
