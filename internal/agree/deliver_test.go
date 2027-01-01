package agree

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// names are the files of a folder.
func names(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	check(t, err)
	var all []string
	for _, e := range entries {
		all = append(all, e.Name())
	}
	return strings.Join(all, " ")
}

// A program that is killed while it judges must leave nothing under the name it was given: a later
// call would find a file there and refuse, and an empty file looks like a verdict that was begun.
func TestTheFileAppearsOnlyWhenItIsWhole(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		dir := t.TempDir()
		file := filepath.Join(dir, "verdict.txt")
		code := Deliver(file, quiet, io.Discard, io.Discard, func() Telling {
			if _, err := os.Lstat(file); err == nil {
				t.Errorf("quiet %v: the file is there while judging", quiet)
			}
			return Telling{"row 2, clean", "the verdict\n", ExitRefused}
		})
		if code != ExitRefused || read(t, file) != "the verdict\n" || names(t, dir) != "verdict.txt" {
			t.Errorf("quiet %v: %d, %q, files %q", quiet, code, read(t, file), names(t, dir))
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("quiet %v: %v, %v", quiet, err, info.Mode())
		}
	}
}

// Somebody else may make the file while we judge. It is not written over.
func TestAFileThatAppearsWhileJudgingStays(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "verdict.txt")
	var out, stderr strings.Builder
	code := Deliver(file, true, &out, &stderr, func() Telling {
		check(t, os.WriteFile(file, []byte("theirs\n"), 0o600))
		return Telling{"row 2, clean", "ours\n", ExitOK}
	})
	if code != ExitUsage || read(t, file) != "theirs\n" || names(t, dir) != "verdict.txt" || out.String() != "" ||
		!strings.Contains(stderr.String(), "writing the verdict: ") {
		t.Errorf("%d, %q, files %q, said %q and %q", code, read(t, file), names(t, dir), out.String(), stderr.String())
	}
}

// With a file that is there already, or a name that cannot be looked at, nothing is judged: judging
// takes long. The message says which of the two it was.
func TestNothingIsJudgedForANameThatCannotBeUsed(t *testing.T) {
	dir := t.TempDir()
	// A link to nowhere is there too.
	check(t, os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "link")))
	check(t, os.WriteFile(filepath.Join(dir, "plain"), nil, 0o600))
	for name, want := range map[string]string{
		"link":              fs.ErrExist.Error(),
		"plain":             fs.ErrExist.Error(),
		"plain/verdict.txt": "not a directory",
	} {
		file := filepath.Join(dir, name)
		var stderr strings.Builder
		code := Deliver(file, true, io.Discard, &stderr, func() Telling {
			t.Errorf("%s: judged", name)
			return Telling{}
		})
		said := stderr.String()
		if code != ExitUsage || !strings.HasPrefix(said, "writing the verdict: ") || !strings.Contains(said, file+": "+want) {
			t.Errorf("%s: %d, said %q, want %q", name, code, said, want)
		}
	}
	if got := names(t, dir); got != "link plain" {
		t.Errorf("files %q", got)
	}
}
