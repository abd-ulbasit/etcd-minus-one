package agree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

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
