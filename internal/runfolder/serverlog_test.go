package runfolder

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func logOf(t testing.TB, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "apiserver.log")
	put(t, path, content)
	return path
}

func TestFirstLineOfALog(t *testing.T) {
	t.Parallel()
	const missing = `the first line is not "run ID"`
	longest := strings.Repeat("1", MaxFirstLine-len("run \n"))
	longLine := strings.Repeat("x", 3*MaxFirstLine) + "\n"
	for name, c := range map[string]struct{ content, id, refused string }{
		"ID":                  {"run id1\n", "id1", ""},
		"longest ID":          {"run " + longest + "\n", longest, ""},
		"one byte too long":   {"run 1" + longest + "\n", "", missing},
		"empty":               {"", "", "the file is empty"},
		"no line end":         {"run id1", "", missing},
		"not first":           {"text\nrun id1\n", "", missing},
		"no ID":               {"run \n", "", missing},
		"another word":        {"ran id1\n", "", missing},
		"twice":               {"run id1\nrun id1\n", "", `line 2 is "run id1"`},
		"later, no line end":  {"run id1\ntext\nrun id0", "", `line 3 is "run id0"`},
		"after long lines":    {"run id1\n" + longLine + longLine + "run id0\n", "", `line 4 is "run id0"`},
		"a carriage return":   {"run id1\nrun id0\r\n", "", `line 2 is "run id0\r"`},
		"other lines":         {"run id1\nrun the thing\n run id0\nrun \nrunning\n", "id1", ""},
		"inside a long line":  {"run id1\n" + strings.Repeat("x", MaxFirstLine) + "run id0\n", "id1", ""},
		"a long line of that": {"run id1\nrun " + strings.Repeat("1", MaxFirstLine) + "\n", "id1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			id, err := readServerLog(logOf(t, c.content))
			switch {
			case c.refused == "" && (err != nil || id != c.id):
				t.Errorf("got %q, %v", id, err)
			case c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)):
				t.Errorf("want %q, got %q, %v", c.refused, id, err)
			}
		})
	}
}

// A real log is long, so the rest is read to its very end.
func TestSecondLogFarIntoTheFile(t *testing.T) {
	t.Parallel()
	const lines = 30000
	path := logOf(t, "run id1\n"+strings.Repeat("some line of the server\n", lines)+"run id0\n")
	want := "line " + strconv.Itoa(lines+2) + ` is "run id0"`
	if _, err := readServerLog(path); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("want %q, got %v", want, err)
	}
}

// A read that fails, at the start or later, is not the end of the file.
func TestCutOffZippedLog(t *testing.T) {
	t.Parallel()
	// 4 bytes short of the end, and right after the gzip header of 10 bytes, where nothing can be unpacked.
	for _, keep := range []func(n int) int{func(n int) int { return n - 4 }, func(int) int { return 10 }} {
		path := logOf(t, "run id1\ntext\n")
		zip(t, path)
		data, err := os.ReadFile(path + ".gz")
		check(t, err)
		put(t, path+".gz", string(data[:keep(len(data))]))
		if id, err := readServerLog(path); err == nil {
			t.Errorf("a cut off log was read as %q", id)
		}
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	path := logOf(t, "text")
	read := func() string {
		in, err := Open(path)
		check(t, err)
		data, err := io.ReadAll(in)
		check(t, err)
		check(t, in.Close())
		return string(data)
	}
	if got := read(); got != "text" {
		t.Errorf("plain: %q", got)
	}
	zip(t, path)
	if got := read(); got != "text" {
		t.Errorf("zipped: %q", got)
	}
	put(t, path, "text")
	for name, want := range map[string]string{
		path:                             "both plain and as .gz",
		path + "-gone":                   "missing, plain and as .gz",
		filepath.Join(path, "not-a-dir"): "not a directory",
	} {
		if _, err := Open(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", name, want, err)
		}
	}
	check(t, os.Remove(path))
	put(t, path+".gz", "not gzip")
	if _, err := Open(path); err == nil {
		t.Error("a file that is not gzip was opened")
	}
}

var errDisk = errors.New("the disk is gone")

// stuckDisk gives no bytes, only err. A reader that does not give up on that would ask for ever.
type stuckDisk struct {
	err   error
	reads int
}

func (d *stuckDisk) Read([]byte) (int, error) {
	if d.reads++; d.reads > 100 {
		panic("the reading did not end")
	}
	return 0, d.err
}

// Not t.Parallel, so that it runs before the tests that read whole files: a reading that never
// gives up would hang in those, and this one ends the test run instead.
func TestReadErrorOrEndEndsTheReading(t *testing.T) {
	for _, c := range []struct{ disk, want error }{{errDisk, errDisk}, {io.EOF, nil}} {
		if err := refuseLaterRunLine(bufio.NewReader(&stuckDisk{err: c.disk})); !errors.Is(err, c.want) {
			t.Errorf("a disk that gives %v: got %v", c.disk, err)
		}
	}
}
