package fits

import (
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

var (
	row4Break = Wanted{4, fired.Break}
	row4Twin  = Wanted{4, fired.Twin}
)

// filesOf is the text of each file that fits reads of a run, cut from real runs. Of row 4 package
// situation has them. One log stands for both runs of the twin.
func filesOf(t *testing.T, w Wanted) map[string]string {
	t.Helper()
	text := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	dir := "../situation/testdata/row4/" + string(w.Variant)
	log := text(dir + "/minus.jsonl")
	return map[string]string{"a/minus.jsonl": log, "b/minus.jsonl": log, "b/audit.jsonl": text(dir + "/audit.jsonl")}
}

// write makes the run folder, zipped as lab/collect.sh does it.
func write(t *testing.T, runs, name string, files map[string]string) {
	t.Helper()
	for to, text := range files {
		path := filepath.Join(runs, name, to+".gz")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		var zipped strings.Builder
		z := gzip.NewWriter(&zipped)
		if _, err := z.Write([]byte(text)); err != nil || z.Close() != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(zipped.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// readOf reads a run made of these files, beside the folders of the two other variants.
func readOf(t *testing.T, w Wanted, files map[string]string) Run {
	t.Helper()
	runs := t.TempDir()
	for _, v := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		if v != w.Variant {
			write(t, runs, fmt.Sprintf("row%d-%s-y", w.Row, v), map[string]string{"b/minus.jsonl": ""})
		}
	}
	write(t, runs, fmt.Sprintf("row%d-%s-x", w.Row, w.Variant), files)
	return ReadRun(runs, w, map[Wanted]time.Duration{w: time.Minute})
}

// The numbers of real runs.
func TestTheNumbersOfRealRuns(t *testing.T) {
	for w, want := range map[Wanted]string{
		row4Break: "row4 break: up 60 s, half second 1.986 s",
		row4Twin:  "row4 twin: up 60 s, held 2.001 s, half second 1.982 s",
	} {
		if r := readOf(t, w, filesOf(t, w)); !r.Folder || r.line() != want {
			t.Errorf("found %s, %+v", r.line(), r)
		}
	}
}

func TestAFolderThatIsNotThereOrTwiceThere(t *testing.T) {
	runs := t.TempDir()
	if r := ReadRun(runs, row4Twin, nil); r.Folder {
		t.Error("no folder was found")
	}
	write(t, runs, "row4-twin-x", filesOf(t, row4Twin))
	write(t, runs, "row4-twin-y", filesOf(t, row4Twin))
	if r := ReadRun(runs, row4Twin, nil); r.Folder || r.Held != nil {
		t.Error("one of two folders was taken")
	}
}

// heldLine finds the line of the log whose message was held, and how to write it anew: on another
// stream, so many microseconds later. later 0 means that it never left.
func heldLine(t *testing.T, log string) func(later int64) string {
	t.Helper()
	for line := range strings.Lines(log) {
		if !strings.Contains(line, `"did":"held"`) {
			continue
		}
		before, rest, _ := strings.Cut(line, `"t_out":`)
		number, after, _ := strings.Cut(rest, ",")
		left, err := strconv.ParseInt(number, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return func(later int64) string {
			if later != 0 {
				return before + `"t_out":` + strconv.FormatInt(left+later, 10) + "," + after
			}
			hash, _, _ := strings.Cut(after[strings.Index(after, `"hash_out":"`)+len(`"hash_out":"`):], `"`)
			return before + `"t_out":0,` + strings.Replace(after, `"hash_out":"`+hash, `"hash_out":"`, 1)
		}
	}
	t.Fatal("no message was held")
	return nil
}

// with puts one more line before the end line.
func with(log, line string) string {
	body, _, _ := strings.Cut(log, `{"kind":"end"`)
	return body + line + fmt.Sprintf(`{"kind":"end","lines":%d}`+"\n", strings.Count(body, "\n")+1)
}

// The longest hold of both runs counts, and the first release. A message that never left has none.
func TestTheLongestHoldAndTheFirstRelease(t *testing.T) {
	log := filesOf(t, row4Twin)["b/minus.jsonl"]
	again := heldLine(t, log)
	longer, shorter, unsent := with(log, again(1_000_000)), with(log, again(-500_000)), with(log, again(0))
	for name, c := range map[string]struct{ a, b, held, half string }{
		"longer in run A":                 {longer, log, "3.001 s", "1.982 s"},
		"longer in run B":                 {log, longer, "3.001 s", "1.982 s"},
		"a shorter one behind the longer": {shorter, shorter, "2.001 s", "1.482 s"},
		"one more that never left":        {unsent, unsent, "2.001 s", "1.982 s"},
	} {
		files := filesOf(t, row4Twin)
		files["a/minus.jsonl"], files["b/minus.jsonl"] = c.a, c.b
		if r := readOf(t, row4Twin, files); seconds(r.Held, 3) != c.held || seconds(r.HalfSecond, 3) != c.half {
			t.Errorf("%s: %s", name, r.line())
		}
	}
}

// What cannot be read gives no number. What package fired says of a log changes none.
func TestNoNumber(t *testing.T) {
	nothingHeld := func(s string) string { return strings.ReplaceAll(s, `"did":"held"`, `"did":""`) }
	cut := func(s string) string { return strings.Replace(s, `"kind":"end"`, `"kind":"cut"`, 1) }
	cases := []struct {
		name, file string
		edit       func(string) string
		w          Wanted
		want       string
	}{
		{"nothing held in run A", "a/minus.jsonl", nothingHeld, row4Twin, "held not read, half second 1.982 s"},
		{"nothing held in run B", "b/minus.jsonl", nothingHeld, row4Twin, "held not read, half second 1.982 s"},
		{"a cut off log", "b/minus.jsonl", cut, row4Twin, "held not read, half second not read"},
		{"a cut off audit log", "b/audit.jsonl", func(s string) string { return s[:len(s)-20] }, row4Break, "half second not read"},
		{"no node asked", "b/audit.jsonl", func(s string) string { return strings.ReplaceAll(s, "system:node:", "system:nobody:") },
			row4Break, "half second not read"},
		{"ghost never left", "b/minus.jsonl", func(s string) string { return strings.ReplaceAll(s, "default/ghost", "default/other") },
			row4Break, "half second not read"},
		{"a log that fired refuses", "b/minus.jsonl", func(s string) string { return strings.Replace(s, `"did":""`, `"did":"swapped"`, 1) },
			row4Break, "half second 1.986 s"},
	}
	for _, c := range cases {
		files := filesOf(t, c.w)
		files[c.file] = c.edit(files[c.file])
		r := readOf(t, c.w, files)
		if want := c.w.String() + ": up 60 s, " + c.want; !r.Folder || r.line() != want {
			t.Errorf("%s: %s", c.name, r.line())
		}
	}
}
