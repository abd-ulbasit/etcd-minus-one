package agree

// What reaches the screen. These tests take standard output and standard error away from the whole
// process, so none of them runs beside another test.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// screened is what a call left on standard output and standard error.
type screened struct {
	code        int
	out, stderr string
}

// screen gives run the two streams of the process, and reads what reached them: what run writes to
// them itself, and what anything else prints.
func screen(t *testing.T, run func(out, stderr *os.File) int) screened {
	t.Helper()
	open := func(name string) *os.File {
		f, err := os.Create(filepath.Join(t.TempDir(), name))
		check(t, err)
		return f
	}
	out, stderr := open("out"), open("err")
	stdout, standardError := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = stdout, standardError }()
	got := screened{code: run(out, stderr)}
	got.out, got.stderr = read(t, out.Name()), read(t, stderr.Name())
	check(t, out.Close())
	check(t, stderr.Close())
	return got
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	check(t, err)
	return string(data)
}

// answerWords are the words that say or hint at an answer.
var answerWords = regexp.MustCompile(`(?i)\b(yes|no|healed|question|noticed)\b`)

// oneLine wants nothing on the screen but the one line, and returns the file.
func oneLine(t *testing.T, about string, try func(file string, out, stderr *os.File) int) (screened, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "verdict.txt")
	got := screen(t, func(out, stderr *os.File) int { return try(file, out, stderr) })
	word := map[int]string{ExitOK: "accepted", ExitRefused: "refused"}[got.code]
	if want := about + ": " + word + ", see " + file + "\n"; got.out != want || got.stderr != "" {
		t.Errorf("exit %d, standard output %q, want %q, standard error %q", got.code, got.out, want, got.stderr)
	}
	if found := answerWords.FindString(strings.ReplaceAll(got.out+got.stderr, file, "")); found != "" {
		t.Errorf("the screen says %q: %q", found, got.out+got.stderr)
	}
	got.out = strings.ReplaceAll(got.out, file, "FILE")
	return got, read(t, file)
}

// endings are folders made from a good one, one for each way judging can end.
var endings = map[string]func(f *folder, number int){
	"good":              func(*folder, int) {},
	"a wrong list":      func(f *folder, _ int) { wrongList(f) },
	"not judgeable":     func(f *folder, _ int) { unjudgeable(f) },
	"etcd prints":       func(f *folder, _ int) { f.damage = brokenStore["Reliable"] },
	"the flag is wrong": func(f *folder, n int) { f.logB = rowLog(n, fired.Clean, "id1", record.PartB) },
	"saved otherwise":   func(f *folder, _ int) { f.savedRun.ID = "other" },
}

// written is one folder of an ending, ready to be judged.
type written struct{ about, ending, dir string }

// writeEndings makes the folders of every row and variant, side by side. Every one has an accepted and
// a refused run. All endings are tried on rows 2 and 5 only, as in rows_test.go: what is told does not
// differ by row, and every folder costs each mutant of this package time.
func writeEndings(t *testing.T) []written {
	var all []written
	var mu sync.Mutex
	shared := t.TempDir() // a folder of a subtest would be gone when it ends
	t.Run("folders", func(t *testing.T) {
		eachRow(t, func(t *testing.T, number int) {
			for _, variant := range variants {
				for name, edit := range endings {
					if number != 2 && number != 5 && name != "good" && name != "etcd prints" {
						continue
					}
					f := goodRow(number, variant, "id1")
					edit(f, number)
					dir, err := os.MkdirTemp(shared, "run-")
					check(t, err)
					f.writeTo(t, dir)
					mu.Lock()
					all = append(all, written{"row " + strconv.Itoa(number) + ", " + string(variant), name, dir})
					mu.Unlock()
				}
			}
		})
	})
	return all
}

func TestScreenOfARunOfRows2To9(t *testing.T) {
	seen := map[int]int{} // exit code to how often
	for _, w := range writeEndings(t) {
		got, text := oneLine(t, w.about, func(file string, out, stderr *os.File) int {
			return TellRun(w.dir, file, out, stderr)
		})
		seen[got.code]++
		if !strings.HasPrefix(text, "row ") && !strings.Contains(text, "\nrow ") {
			t.Errorf("%s, %s: the file has no verdict:\n%s", w.about, w.ending, text)
		}
	}
	if seen[ExitOK] == 0 || seen[ExitRefused] == 0 || len(seen) != 2 {
		t.Errorf("want both accepted and refused runs, got %v", seen)
	}
}

// A break tells nothing by its line or its exit code: all yes and a no look the same.
func TestScreenOfABreakIsTheSameWithANo(t *testing.T) {
	for number := 2; number <= 9; number++ {
		var got []screened
		for _, name := range []string{"good", "a wrong list"} {
			f := goodRow(number, fired.Break, "id1")
			endings[name](f, number)
			dir := f.write(t)
			told, text := oneLine(t, "row "+strconv.Itoa(number)+", break", func(file string, out, stderr *os.File) int {
				return TellRun(dir, file, out, stderr)
			})
			if answerWords.FindString(text) == "" {
				t.Errorf("the file has no answers:\n%s", text)
			}
			got = append(got, told)
		}
		if got[0] != got[1] || got[0].code != ExitOK {
			t.Errorf("row %d: with all yes %+v, with a no %+v", number, got[0], got[1])
		}
	}
}

// What etcd's validator prints is in the file, not lost.
func TestWhatEtcdPrintsGoesIntoTheFile(t *testing.T) {
	f := goodRow(2, fired.Twin, "id1")
	f.damage = brokenStore["Reliable"]
	dir := f.write(t)
	loud := screen(t, func(_, _ *os.File) int { return Judge(dir).ExitCode() })
	if loud.out == "" {
		t.Fatal("want a folder on which etcd's validator prints")
	}
	_, text := oneLine(t, "row 2, twin", func(file string, out, stderr *os.File) int {
		return TellRun(dir, file, out, stderr)
	})
	if strings.HasPrefix(text, "row ") {
		t.Errorf("what etcd printed is not in the file:\n%s", text)
	}
}

// The line does not repeat what want.json says.
func TestScreenOfAnUnknownVariant(t *testing.T) {
	f := goodRow(2, fired.Clean, "id1")
	f.want = `{"row":2,"variant":"healed","run":"id1"}`
	dir := f.write(t)
	oneLine(t, "row 2, unknown variant", func(file string, out, stderr *os.File) int {
		return TellRun(dir, file, out, stderr)
	})
}

// Nine runs, told. Row 8 has four answers.
func TestScreenOfASet(t *testing.T) {
	noList := only(1, wrongList) // one break of three differs: the set is refused
	for _, c := range []struct {
		number, code int
		edit         func(int, *folder)
	}{{2, ExitOK, nil}, {8, ExitOK, nil}, {2, ExitRefused, noList},
		{2, ExitRefused, only(4, func(f *folder) { f.damage = brokenStore["Reliable"] })}} {
		dirs := nineOf(t, c.number, c.edit)
		got, text := oneLine(t, "row "+strconv.Itoa(c.number)+", all variants", func(file string, out, stderr *os.File) int {
			return TellRow(rows.All()[c.number-1], dirs, "", file, out, stderr)
		})
		if got.code != c.code || answerWords.FindString(text) == "" {
			t.Errorf("row %d: exit %d, want %d:\n%s", c.number, got.code, c.code, text)
		}
	}
}

// refusedOnScreen wants a usage error that says only why nothing was judged. It returns that reason.
func refusedOnScreen(t *testing.T, want string, try func(out, stderr *os.File) int) string {
	t.Helper()
	got := screen(t, try)
	if got.code != ExitUsage || got.out != "" || !strings.Contains(got.stderr, want) ||
		strings.Count(got.stderr, "\n") != 1 {
		t.Errorf("exit %d, standard output %q, standard error %q, want only %q", got.code, got.out, got.stderr, want)
	}
	return got.stderr
}

// needsFile is the refusal to judge rows 2 to 9 without -o.
func needsFile(t *testing.T, try func(out, stderr *os.File) int) {
	t.Helper()
	if text := refusedOnScreen(t, "give -o FILE", try); answerWords.MatchString(text) {
		t.Errorf("the screen says an answer word: %q", text)
	}
}

func TestRows2To9NeedAFile(t *testing.T) {
	for number := 2; number <= 9; number++ {
		for _, variant := range variants {
			f := goodRow(number, variant, "id1")
			f.damage = brokenStore["Reliable"] // etcd would print, if it were asked
			dir := f.write(t)
			needsFile(t, func(out, stderr *os.File) int {
				return TellRun(dir, "", out, stderr)
			})
			// Row 1 asked for, a folder of another row given.
			for _, asked := range []int{1, number} {
				needsFile(t, func(out, stderr *os.File) int {
					return TellRow(rows.All()[asked-1], []string{dir}, "", "", out, stderr)
				})
			}
		}
	}
	// The row asked for is enough.
	needsFile(t, func(out, stderr *os.File) int {
		return TellRow(rows.All()[1], nil, "", "", out, stderr)
	})
}

// A folder whose row cannot be told may be of any row, so what run A saved is not judged.
func TestScreenOfAFolderWithoutARow(t *testing.T) {
	f := goodRow(2, fired.Twin, "id1")
	f.want, f.damage = `{"row":`, brokenStore["Reliable"]
	dir := f.write(t)
	got := screen(t, func(out, stderr *os.File) int { return TellRun(dir, "", out, stderr) })
	if got.code != ExitRefused || got.stderr != "" || !strings.HasPrefix(got.out, "row 0, ") {
		t.Errorf("exit %d, standard output %q, standard error %q", got.code, got.out, got.stderr)
	}
}

func TestTheFileMustBeNewAndWritable(t *testing.T) {
	old := filepath.Join(t.TempDir(), "old.txt")
	check(t, os.WriteFile(old, []byte("an old verdict\n"), 0o600))
	for _, number := range []int{1, 2} {
		dir := goodRow(number, fired.Break, "id1").write(t)
		for _, file := range []string{old, filepath.Join(t.TempDir(), "missing", "verdict.txt")} {
			refusedOnScreen(t, "writing the verdict: ", func(out, stderr *os.File) int {
				return TellRun(dir, file, out, stderr)
			})
			refusedOnScreen(t, "writing the verdict: ", func(out, stderr *os.File) int {
				return TellRow(rows.All()[number-1], []string{dir}, "", file, out, stderr)
			})
		}
	}
	if got := read(t, old); got != "an old verdict\n" {
		t.Errorf("the old file was changed: %q", got)
	}
}

// Row 1 is told as before, and with -o the file holds those bytes.
func TestRow1InAFileIsWhatIsPrinted(t *testing.T) {
	dir := good(fired.Break, "id1").write(t)
	for name, try := range map[string]func(file string, out, stderr *os.File) int{
		"run": func(file string, out, stderr *os.File) int { return TellRun(dir, file, out, stderr) },
		"agree": func(file string, out, stderr *os.File) int {
			return TellRow(rows.All()[0], []string{dir}, "", file, out, stderr)
		},
	} {
		// cmd/verdict sends what else prints to standard output to standard error, and so does this.
		asMain := func(file string) screened {
			return screen(t, func(out, stderr *os.File) int {
				os.Stdout = stderr
				return try(file, out, stderr)
			})
		}
		printed := asMain("")
		file := filepath.Join(t.TempDir(), "verdict.txt")
		written := asMain(file)
		if text := read(t, file); text != printed.out || text == "" || written.out != "" || written.code != printed.code {
			t.Errorf("%s: printed %d:\n%s\nin the file, exit %d:\n%s", name, printed.code, printed.out, written.code, text)
		}
	}
}

// Both streams of the process go into the file while judging, and are given back after it.
func TestBothStreamsGoIntoTheFile(t *testing.T) {
	_, text := oneLine(t, "row 2, clean", func(file string, out, stderr *os.File) int {
		return deliver(file, true, out, stderr, func() telling {
			fmt.Fprintln(os.Stdout, "question 1: printed on standard output")
			fmt.Fprintln(os.Stderr, "question 2: printed on standard error")
			return telling{"row 2, clean", "the verdict\n", ExitOK}
		})
	})
	want := "question 1: printed on standard output\nquestion 2: printed on standard error\nthe verdict\n"
	if text != want {
		t.Errorf("the file holds %q, want %q", text, want)
	}
}

// A folder of another row that want.json calls row 1 is told on the screen, as row 1 is. So what etcd
// would print about it must not be asked for.
func TestScreenOfAFolderThatSaysItIsRow1(t *testing.T) {
	for name, c := range map[string]struct {
		number  int
		variant fired.Variant
		want    string
	}{
		"says row 1":    {2, fired.Twin, `{"row":1,"variant":"twin","run":"id1"}`},
		"row 1 is last": {2, fired.Twin, `{"row":2,"variant":"twin","run":"id1","row":1}`},
		"Row 1 is last": {2, fired.Twin, `{"row":2,"variant":"twin","run":"id1","Row":1}`},
		// Row 7 has no flag, as a clean run has none.
		"a break of row 7": {7, fired.Break, `{"row":1,"variant":"break","run":"id1"}`},
		"a twin of row 7":  {7, fired.Twin, `{"row":1,"variant":"twin","run":"id1"}`},
		// Two wrong words: only its flag, or in row 7 the stops of etcd, tell that it is no clean run.
		"a break of row 2 as clean": {2, fired.Break, `{"row":1,"variant":"clean","run":"id1"}`},
		"a break of row 7 as clean": {7, fired.Break, `{"row":1,"variant":"clean","run":"id1"}`},
		"a twin of row 7 as clean":  {7, fired.Twin, `{"row":1,"variant":"clean","run":"id1"}`},
	} {
		f := goodRow(c.number, c.variant, "id1")
		f.want, f.damage = c.want, brokenStore["Reliable"]
		dir := f.write(t)
		got := screen(t, func(out, stderr *os.File) int { return TellRun(dir, "", out, stderr) })
		// What etcd prints would stand before the verdict.
		if got.code != ExitRefused || got.stderr != "" || !strings.HasPrefix(got.out, "row ") {
			t.Errorf("%s: exit %d, standard output %q, standard error %q", name, got.code, got.out, got.stderr)
		}
	}
}

// A folder with files of two runs may hold run A of rows 2 to 9 beside a clean run B of row 1. It is
// refused in the end, but nothing that etcd would print about it may come first.
func TestScreenOfAFolderOfTwoRuns(t *testing.T) {
	other := goodRow(7, fired.Break, "id2")
	for name, mix := range map[string]func(*folder){
		"run A is of row 7":             func(f *folder) { f.logA, f.savedRun = other.logA, other.savedRun },
		"only what it saved is":         func(f *folder) { f.savedRun = other.savedRun },
		"the observation is of another": func(f *folder) { f.observation.Run.ID = "id2" },
	} {
		f := goodRow(7, fired.Clean, "id1")
		f.want, f.damage = `{"row":1,"variant":"clean","run":"id1"}`, brokenStore["Reliable"]
		mix(f)
		dir := f.write(t)
		got := screen(t, func(out, stderr *os.File) int { return TellRun(dir, "", out, stderr) })
		if got.code != ExitRefused || got.stderr != "" || !strings.HasPrefix(got.out, "row ") ||
			!strings.Contains(got.out, "run IDs differ") {
			t.Errorf("%s: exit %d, standard output %q, standard error %q", name, got.code, got.out, got.stderr)
		}
	}
}
