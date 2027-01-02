package clusterverdict

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// A folder given as "." is named by its last part too, not ".".
func TestTheNameOfAFolder(t *testing.T) {
	t.Parallel()
	here, err := os.Getwd()
	check(t, err)
	for _, given := range []string{".", "./", here, here + "/"} {
		if got := shortName(given); got != filepath.Base(here) {
			t.Errorf("%q is named %q", given, got)
		}
	}
}

// A file of a verdict may be published. It names a folder by its last part, whatever path it was given
// as, also where a reason quotes an error about a file.
func TestNoFullPathIsInAVerdict(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks(root)
	check(t, err)
	folder := func(name string, damage ...string) string {
		f := newFixture(1, fired.Twin, "id1")
		f.build()
		dir := filepath.Join(root, "somewhere", name)
		f.writeTo(t, dir)
		for _, file := range damage {
			check(t, os.RemoveAll(filepath.Join(dir, file)))
		}
		return dir
	}
	dirs := []string{folder("good"), folder("noaudit", "b/audit.jsonl"), folder("nowant", "want.json"),
		folder("nosaved", "a/saved/result.json"), folder("nolog", "b/apiserver-1.log", "b/minus.jsonl"),
		filepath.Join(root, "somewhere", "gone") + "/"}
	var all []any
	for _, dir := range dirs {
		run := Judge(dir)
		if run.Dir != filepath.Base(dir) {
			t.Errorf("%s is named %q", dir, run.Dir)
		}
		all = append(all, run)
	}
	all = append(all, Agree(1, dirs, filepath.Join(root, "norules")))
	data, err := json.Marshal(all)
	check(t, err)
	for _, path := range []string{root, resolved} {
		if i := strings.Index(string(data), path); i >= 0 {
			t.Errorf("a full path: %.200s", data[i:])
		}
	}
	if !strings.Contains(string(data), "noaudit: b/audit.jsonl: ") {
		t.Errorf("the reasons do not name the folder: %.600s", data)
	}
}

// A relative path can pass through a home folder too, and a reason may quote it. Not parallel: it
// changes the working folder.
func TestNoRelativePathIsInAVerdict(t *testing.T) {
	root := t.TempDir()
	for name, damage := range map[string]string{"noaudit": "b/audit.jsonl", "nosaved": "a/saved/result.json",
		"nowant": "want.json", "nolog": "b/apiserver-1.log"} {
		f := newFixture(1, fired.Twin, "id1")
		f.build()
		dir := filepath.Join(root, "somewhere", name)
		f.writeTo(t, dir)
		check(t, os.Remove(filepath.Join(dir, damage)))
	}
	t.Chdir(root)
	var all []any
	for _, dir := range []string{"./somewhere/noaudit", "somewhere/nosaved/", "somewhere//nowant",
		"./somewhere/../somewhere/nolog"} {
		run := Judge(dir)
		if len(run.Refusals) == 0 {
			t.Errorf("%s: accepted", dir)
		}
		all = append(all, run)
	}
	all = append(all, Agree(1, []string{"somewhere/noaudit"}, "somewhere/../somewhere/norules"))
	data, err := json.Marshal(all)
	check(t, err)
	if i := strings.Index(string(data), "somewhere"); i >= 0 {
		t.Errorf("a part of a path: %.200s", data[max(0, i-100):])
	}
}
