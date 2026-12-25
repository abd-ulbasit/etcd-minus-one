package runfolder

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
		read := &Folder{}
		read.readWant(path, known)
		if len(read.Problems) > 0 {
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
		if len(fields) != 3 || tokens != 8 || fields["row"] != 1.0 || fields["run"] != read.ID || read.ID == "" ||
			fields["variant"] != string(read.Variant) || !slices.Contains(variants, read.Variant) {
			t.Errorf("accepted: %q", text)
		}
	})
}

// A log of the API server is accepted only when its first line, with its end, is "run " and the ID,
// and no later line is "run " and one word.
func FuzzFirstLine(f *testing.F) {
	for _, seed := range []string{"run id1\nI1223 ...\n", "run id1", "run id1\r\n", "run \n", "run\n",
		"text\nrun id1\n", "run id1\nrun id0\n", "run id1\ntext\nrun id0", "run id1\nrun the thing\n",
		"run id1\n" + strings.Repeat("x", MaxFirstLine) + "run id0\n",
		"run " + strings.Repeat("1", MaxFirstLine) + "\n", ``} {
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
		if id == "" || !ended || first != "run "+id || len(first) >= MaxFirstLine {
			t.Errorf("accepted %q with ID %q", text, id)
		}
		for _, line := range strings.Split(rest, "\n") {
			if strings.HasPrefix(line, "run ") && len(strings.Fields(line)) == 2 && len(line) < MaxFirstLine {
				t.Errorf("accepted %q with the line %q", text, line)
			}
		}
	})
}
