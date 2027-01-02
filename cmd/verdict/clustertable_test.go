package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
)

func TestTheCommandOfTheSecondTable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "TABLE.md")
	all := []string{"-rules", "chart", "-loaded", "rules.yaml", "-o", file, "a", "b"}
	var said strings.Builder
	good := func(dirs []string, rules, loaded string) (string, error) {
		return "## made\n" + strings.Join(append(dirs, rules, loaded), " "), nil
	}
	if code := writeClusterTable(good, all, &said); code != agree.ExitOK {
		t.Fatalf("%d, %s", code, said.String())
	}
	if code := writeClusterTable(good, all, &said); code != agree.ExitOK {
		t.Fatalf("over itself: %d, %s", code, said.String())
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "## made\na b chart rules.yaml" {
		t.Errorf("%q, %v", data, err)
	}
	bad := func([]string, string, string) (string, error) { return "half", errors.New("invented reason") }
	said.Reset()
	if code := writeClusterTable(bad, all, &said); code != agree.ExitRefused ||
		!strings.Contains(said.String(), "invented reason") {
		t.Errorf("%d, %s", code, said.String())
	}
	if data, _ := os.ReadFile(file); string(data) != "## made\na b chart rules.yaml" {
		t.Errorf("a refused table replaced the file: %q", data)
	}
	first := filepath.Join(t.TempDir(), "TABLE.md")
	if err := os.WriteFile(first, []byte("## The first table\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said.Reset()
	if code := writeClusterTable(good, []string{"-rules", "c", "-loaded", "l", "-o", first, "a"}, &said); code !=
		agree.ExitRefused || !strings.Contains(said.String(), "holds something else") {
		t.Errorf("over another table: %d, %s", code, said.String())
	}
	if data, _ := os.ReadFile(first); string(data) != "## The first table\n" {
		t.Errorf("the other table was replaced: %q", data)
	}
	for name, args := range map[string][]string{"no rules": all[2:], "no loaded": {"-rules", "c", "-o", file},
		"no file": {"-rules", "c", "-loaded", "l", "a"}, "an unknown flag": {"-x"},
		"a flag behind a folder": append(all, "-o")} {
		said.Reset()
		if code := writeClusterTable(good, args, &said); code != agree.ExitUsage || said.Len() == 0 {
			t.Errorf("%s: %d, %s", name, code, said.String())
		}
	}
	said.Reset()
	if code := verdict([]string{"cluster-table"}, &said, &said); code != agree.ExitUsage ||
		!strings.Contains(said.String(), "verdict cluster-table -rules DIR -loaded FILE -o FILE DIR...") {
		t.Errorf("%d, %s", code, said.String())
	}
	// The command reads with table.Cluster: only that one says what it could not read.
	said.Reset()
	args := []string{"cluster-table", "-rules", "c", "-loaded", "no-such-file", "-o", file, t.TempDir()}
	if code := verdict(args, &said, &said); code != agree.ExitRefused ||
		!strings.Contains(said.String(), "reading the alert rules that the cluster loads") {
		t.Errorf("%d, %s", code, said.String())
	}
}
