package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

func TestOtherPrintingGoesToStandardError(t *testing.T) {
	stdout := os.Stdout
	defer func() { os.Stdout = stdout }()
	if out := keepOutputForVerdicts(); out != stdout || os.Stdout != os.Stderr {
		t.Error("verdicts go to standard output, everything else to standard error")
	}
}

func TestCommandLine(t *testing.T) {
	cases := []struct {
		args []string
		code int
		want string
	}{
		{nil, agree.ExitUsage, "usage"},
		{[]string{"run"}, agree.ExitUsage, "usage"},
		{[]string{"run", "a", "b"}, agree.ExitUsage, "usage"},
		{[]string{"run", "-rules"}, agree.ExitUsage, "usage"},
		{[]string{"judge", "a"}, agree.ExitUsage, "usage"},
		{[]string{"agree", "-nothing"}, agree.ExitUsage, "usage"},
		{[]string{"agree", "a", "-rules", "b"}, agree.ExitUsage, "flags go before the folders"},
		{[]string{"run", "no-such-folder"}, agree.ExitRefused, "refused: want.json"},
		{[]string{"agree"}, agree.ExitRefused, "want exactly 9 folders, got 0"},
		{[]string{"agree", "-rules", "no-such-rules", "x"}, agree.ExitRefused, "no-such-rules"},
		// A first word that is a number is the row. A folder of that name is written ./2.
		// Rows 2 to 9 are judged only into a file.
		{[]string{"agree", "2"}, agree.ExitUsage, "give -o FILE"},
		{[]string{"agree", "-rules", "no-such-rules", "2", "x"}, agree.ExitUsage, "give -o FILE"},
		{[]string{"run", "-o", "", "a"}, agree.ExitUsage, "the name is empty"},
		{[]string{"run", "a", "-o", "f"}, agree.ExitUsage, "usage"},
		{[]string{"agree", "a", "-o", "f"}, agree.ExitUsage, "flags go before the folders"},
		{[]string{"agree", "./2"}, agree.ExitRefused, "want exactly 9 folders, got 1"},
		{[]string{"agree", "10", "x"}, agree.ExitUsage, "there is no such row"},
		{[]string{"agree", "0"}, agree.ExitUsage, "there is no such row"},
		{[]string{"agree", "2", "-rules", "b"}, agree.ExitUsage, "flags go before"},
	}
	for _, c := range cases {
		var out, errors strings.Builder
		code := verdict(c.args, &out, &errors)
		if text := out.String() + errors.String(); code != c.code || !strings.Contains(text, c.want) {
			t.Errorf("%q: exit %d, want %d and %q in:\n%s", c.args, code, c.code, c.want, text)
		}
	}
}

// The row reaches the judge: a folder of another row is named.
func TestAgreeAsksForTheRow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "want.json"), []byte(`{"row":4,"variant":"clean","run":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]string{"3": "row 3 was asked for", "": "row 1 was asked for"} {
		var out, errors strings.Builder
		file := filepath.Join(t.TempDir(), "verdict.txt")
		line := append([]string{"agree", "-o", file}, strings.Fields(args)...)
		code := verdict(append(line, dir), &out, &errors)
		if text, err := os.ReadFile(file); err != nil || code != agree.ExitRefused || !strings.Contains(string(text), want) {
			t.Errorf("%q: exit %d, %v, want %q in:\n%s", args, code, err, want, text)
		}
	}
}

// -o reaches the judge in both forms: the verdict is in the file.
func TestOFlagNamesTheFile(t *testing.T) {
	for _, command := range []string{"run", "agree"} {
		var out, errors strings.Builder
		file := filepath.Join(t.TempDir(), "verdict.txt")
		code := verdict([]string{command, "-o", file, "no-such-folder"}, &out, &errors)
		text, err := os.ReadFile(file)
		if err != nil || code != agree.ExitRefused || !strings.Contains(string(text), "refused: ") || out.String() != "" {
			t.Errorf("%s: exit %d, %v, printed %q, the file:\n%s", command, code, err, out.String(), text)
		}
	}
}
