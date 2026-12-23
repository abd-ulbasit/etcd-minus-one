package agree

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// Runs side by side restart at about the same time, so only the ID can tell their logs apart.
// Run 0 is a break and run 3 a twin.
func TestAgreeRefusesLogsSwappedBetweenRuns(t *testing.T) {
	for _, name := range []string{"apiserver-1.log", "apiserver-2.log"} {
		t.Run(name, func(t *testing.T) {
			dirs := nine(t, nil)
			one, other := filepath.Join(dirs[0], "b", name), filepath.Join(dirs[3], "b", name)
			held := one + ".held"
			check(t, os.Rename(one, held))
			check(t, os.Rename(other, one))
			check(t, os.Rename(held, other))
			a := Agree(dirs, "")
			for dir, ids := range map[string][2]string{dirs[0]: {"id0", "id3"}, dirs[3]: {"id3", "id0"}} {
				want := `run IDs differ: want.json has "` + ids[0] + `", b/` + name + ` has "` + ids[1] + `"`
				wantReason(t, a, want)
				if got := Judge(dir).Refusals; !slices.Equal(got, []string{want}) {
					t.Errorf("want only %q, got %q", want, got)
				}
			}
		})
	}
}

func TestLogWithoutItsRunID(t *testing.T) {
	const missing = `the first line is not "run ID"`
	cases := map[string]struct{ first, want string }{
		"no line":             {"", missing},
		"not first":           {"text\nrun id1\n", missing},
		"after an empty line": {"\nrun id1\n", missing},
		"no ID":               {"run \n", missing},
		"only the word":       {"run\n", missing},
		"another word":        {"ran id1\n", missing},
		"too long":            {"run " + strings.Repeat("1", maxFirstLine) + "\n", missing},
		"another ID":          {"run other\n", `has "other"`},
		"more after the ID":   {"run id1 \n", `has "id1 "`},
	}
	for name, c := range cases {
		for n := 1; n <= 2; n++ {
			log := "apiserver-" + strconv.Itoa(n) + ".log"
			t.Run(name+" in "+log, func(t *testing.T) {
				f := good(fired.Break, "id1")
				*[]*string{&f.first1, &f.first2}[n-1] = c.first
				run := refused(t, f.write(t), c.want)
				if run.judged || len(run.Refusals) != 1 || !strings.Contains(run.Refusals[0], "b/"+log) {
					t.Errorf("want one reason that names %s, got %q", log, run.Refusals)
				}
			})
		}
	}
}
