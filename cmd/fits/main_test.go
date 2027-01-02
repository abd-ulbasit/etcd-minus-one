package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The command with a run that left no folder: it reads all its texts and cannot tell.
func TestTheCommandLine(t *testing.T) {
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	log := file("run.log", "row4-break: the cluster done in 44s\n")
	slow := file("slow.log", "row4-break: the cluster done in 181s\n")
	good, bad := file("machine", "9000000 80000000\n"), file("bad", "much\n")
	all := []string{"-log", log, "-machine", good, "-runs", dir}
	cases := []struct {
		args []string
		code int
		says string
	}{
		{append(all, "4:break"), exitCannotTell, "cannot tell: one run folder (row4 break), half second (row4 break)"},
		{[]string{"-log", slow, "-machine", good, "-runs", dir, "4:break"}, exitDoesNotFit, "does not fit: cluster up"},
		{append(all, "4:twin"), exitCannotTell, "row4 break, which was not named"},
		{all, exitCannotTell, "usage:"},
		{[]string{"-machine", good, "-runs", dir, "4:break"}, exitCannotTell, "usage:"},
		{append(all, "4:brake"), exitCannotTell, "want ROW:VARIANT"},
		{append(all, "4:break", "4:break"), exitCannotTell, "is there twice"},
		{[]string{"-log", dir + "/none", "-machine", good, "-runs", dir, "4:break"}, exitCannotTell, "the log of run.sh"},
		{[]string{"-log", log, "-machine", dir + "/none", "-runs", dir, "4:break"}, exitCannotTell, "the samples"},
		{[]string{"-log", log, "-machine", bad, "-runs", dir, "4:break"}, exitCannotTell, "sample 1"},
		{[]string{"-nothing"}, exitCannotTell, "usage:"},
	}
	for _, c := range cases {
		var out, stderr strings.Builder
		code := run(c.args, &out, &stderr)
		if said := out.String() + stderr.String(); code != c.code || !strings.Contains(said, c.says) {
			t.Errorf("%q: %d %q", c.args, code, said)
		}
	}
}

// With a folder that has all a clean run must have, the command says fits and ends with 0.
func TestFits(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "row1-clean-x"), 0o700); err != nil {
		t.Fatal(err)
	}
	log, machine := filepath.Join(dir, "run.log"), filepath.Join(dir, "machine")
	for path, content := range map[string]string{
		log: "row1-clean: the cluster done in 44s\n", machine: "9000000 80000000\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, stderr strings.Builder
	if code := run([]string{"-log", log, "-machine", machine, "-runs", dir, "1:clean"}, &out, &stderr); code != exitFits ||
		!strings.HasSuffix(out.String(), "\nfits\n") {
		t.Errorf("%d %q %q", code, out.String(), stderr.String())
	}
}
