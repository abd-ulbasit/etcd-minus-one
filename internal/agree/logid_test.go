package agree

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// Runs side by side restart at about the same time, so only the ID can tell their logs apart.
// Run 0 is a break and run 3 a twin.
func TestAgreeRefusesLogsSwappedBetweenRuns(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"apiserver-1.log", "apiserver-2.log"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
	t.Parallel()
	const missing = `the first line is not "run ID"`
	cases := map[string]struct{ first, want string }{
		"no line":             {"", missing},
		"not first":           {"text\nrun id1\n", missing},
		"after an empty line": {"\nrun id1\n", missing},
		"no ID":               {"run \n", missing},
		"only the word":       {"run\n", missing},
		"another word":        {"ran id1\n", missing},
		"too long":            {"run " + strings.Repeat("1", runfolder.MaxFirstLine) + "\n", missing},
		"another ID":          {"run other\n", `has "other"`},
		"more after the ID":   {"run id1 \n", `has "id1 "`},
		"the start of the ID": {"run id\n", `has "id"`},
		"a carriage return":   {"run id1\r\n", `has "id1\r"`},
		"twice":               {"run id1\nrun id1\n", `line 2 is "run id1"`},
		"twice, another ID":   {"run id1\nrun other\n", `line 2 is "run other"`},
	}
	for name, c := range cases {
		for n := 1; n <= 2; n++ {
			log := "apiserver-" + strconv.Itoa(n) + ".log"
			t.Run(name+" in "+log, func(t *testing.T) {
				t.Parallel()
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

// The script writes the line with its end. Without one, the writing may have stopped in the ID.
func TestLogThatEndsInItsFirstLine(t *testing.T) {
	t.Parallel()
	dir := good(fired.Break, "id1").write(t)
	check(t, os.WriteFile(filepath.Join(dir, "b", "apiserver-1.log"), []byte("run id1"), 0o600))
	refused(t, dir, `b/apiserver-1.log: the first line is not "run ID"`)
}

// The log of another run after the right one: its lines would count for this run.
func TestLogWithASecondLogAppended(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 3*runfolder.MaxFirstLine) + "\n"
	for name, c := range map[string]struct {
		appended string
		zipped   bool
		want     string
	}{
		"plain":            {"run id0\n" + klogAt(1, "other"), false, `line 5 is "run id0"`},
		"zipped":           {"run id0\n" + klogAt(1, "other"), true, `line 5 is "run id0"`},
		"after long lines": {long + long + "run id0\n", false, `line 7 is "run id0"`},
		"no line end":      {"run id0", false, `line 5 is "run id0"`},
		"carriage return":  {"run id0\r\n", false, `line 5 is "run id0\r"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := good(fired.Break, "id1")
			f.log1 += c.appended
			dir := f.write(t)
			if c.zipped {
				zip(t, filepath.Join(dir, "b", "apiserver-1.log"))
			}
			run := refused(t, dir, "b/apiserver-1.log: "+c.want)
			if len(run.Refusals) != 1 {
				t.Errorf("want one reason, got %q", run.Refusals)
			}
		})
	}
}

// A real log is long, so the rest is read to its very end, however far that is.
func TestLogWithASecondLogFarIntoTheFile(t *testing.T) {
	t.Parallel()
	const lines = 30000
	klog := strings.Repeat(klogAt(1, "other"), lines)
	if len(klog) < 1<<20 {
		t.Fatalf("the log is only %d bytes", len(klog))
	}
	f := good(fired.Break, "id1")
	// The line of the run ID comes before f.log1, and 1 makes the next line the appended one.
	number := 1 + strings.Count(f.log1, "\n") + lines + 1
	f.log1 += klog + "run id0\n"
	refused(t, f.write(t), "b/apiserver-1.log: line "+strconv.Itoa(number)+` is "run id0"`)
}

// Only a line of the shape "run WORD" is the line of another run. A long line is held in pieces,
// and a piece in its middle is not a line.
func TestLogWithOtherLinesLikeTheRunID(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.log1 += "run the thing\n run id0\nrun \nrunning\n" +
		strings.Repeat("x", runfolder.MaxFirstLine) + "run id0\n" + "run " + strings.Repeat("1", runfolder.MaxFirstLine) + "\n"
	if got := Judge(f.write(t)).Refusals; len(got) > 0 {
		t.Errorf("refused: %q", got)
	}
}
