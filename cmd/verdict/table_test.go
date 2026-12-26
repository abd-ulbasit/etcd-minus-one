package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

func row1(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob("../../docs/evidence/row1/*-*")
	if err != nil || len(dirs) != 9 {
		t.Fatalf("%q %v", dirs, err)
	}
	return dirs
}

func TestTableAndStopRuleCommandLine(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "TABLE.md")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"table"}, agree.ExitUsage, "usage"},
		{[]string{"table", "-o", file}, agree.ExitUsage, "usage"},
		{[]string{"table", "-rules", dir}, agree.ExitUsage, "usage"},
		{[]string{"table", "-rules", dir, "-o", file, "a", "-x"}, agree.ExitUsage, "flags go before the folders"},
		{[]string{"table", "-nothing"}, agree.ExitUsage, "usage"},
		{[]string{"stop-rule", "-x"}, agree.ExitUsage, "usage"},
		{[]string{"table", "-rules", dir, "-o", file}, agree.ExitRefused, "row 1 has 0 runs, want 9"},
		{append([]string{"table", "-rules", dir, "-o", file}, row1(t)...), agree.ExitRefused, "row 9 has 0 runs, want 9"},
	} {
		var out, errors strings.Builder
		code := verdict(c.args, &out, &errors)
		if text := out.String() + errors.String(); code != c.code || !strings.Contains(text, c.want) || out.Len() > 0 {
			t.Errorf("%q: exit %d, want %d and %q in:\n%s", c.args, code, c.code, c.want, text)
		}
	}
	// A table that cannot be written leaves the old one.
	if text, err := os.ReadFile(file); err != nil || string(text) != "old" {
		t.Errorf("%q %v", text, err)
	}
}

// The stop rule prints one line, and it names no row and gives no number.
func TestStopRuleWithoutAllRunsSaysOneLine(t *testing.T) {
	var out, errors strings.Builder
	code := verdict(append([]string{"stop-rule"}, row1(t)...), &out, &errors)
	text := errors.String()
	if code != agree.ExitRefused || out.Len() > 0 || strings.Count(text, "\n") != 1 ||
		strings.ContainsAny(text, "0123456789") {
		t.Errorf("exit %d, %q, %q", code, out.String(), text)
	}
}

func TestPublishReplacesTheWholeFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "TABLE.md")
	for _, text := range []string{"a long first text\n", "short\n"} {
		if err := publish(file, text); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(file)
		if err != nil || string(got) != text {
			t.Errorf("%q %v", got, err)
		}
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("%v %v", info.Mode(), err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("%v %v", left, err)
	}
	if err := publish(filepath.Join(dir, "no", "TABLE.md"), "x"); err == nil {
		t.Error("a folder that is not there passed")
	}
}

// etcd's validator prints what was wrong with a break. None of it may reach the screen or a log.
func TestQuietlyThrowsPrintingAway(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = write, write
	err = quietly(func() {
		fmt.Println("secret")
		fmt.Fprintln(os.Stderr, "secret")
	})
	fmt.Print("after")
	os.Stdout, os.Stderr = stdout, stderr
	write.Close()
	got := make([]byte, 100)
	n, _ := read.Read(got)
	if err != nil || string(got[:n]) != "after" {
		t.Errorf("%q %v", got[:n], err)
	}
}
