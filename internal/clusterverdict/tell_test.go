package clusterverdict

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

// Not parallel: telling turns standard output to nowhere, which is one for the whole program.
func TestTelling(t *testing.T) {
	folder := func(variant fired.Variant) string {
		f := newFixture(1, variant, "id1")
		f.build()
		dir := filepath.Join(t.TempDir(), "run")
		f.writeTo(t, dir)
		return dir
	}
	// etcd's checker prints what it found in this one.
	dir := folder(fired.Break)
	var out, stderr strings.Builder
	if code := TellRun(dir, "", &out, &stderr); code != agree.ExitUsage || out.String() != "" ||
		!strings.Contains(stderr.String(), "give -o FILE") {
		t.Errorf("without a file: %d, %q, %q", code, out.String(), stderr.String())
	}
	file := filepath.Join(t.TempDir(), "verdict.json")
	stdout := os.Stdout
	code := TellRun(dir, file, &out, &stderr)
	if os.Stdout != stdout {
		t.Fatal("standard output was not put back")
	}
	if code != agree.ExitOK || out.String() != "cluster, row 1, break: accepted, see "+file+"\n" {
		t.Errorf("%d, %q", code, out.String())
	}
	var run Run
	data, err := os.ReadFile(file)
	check(t, err)
	if err := json.Unmarshal(data, &run); err != nil || !run.Accepted || len(run.Steps) != 3 {
		t.Errorf("%v: %.300s", err, data)
	}
	if code := TellRun(dir, file, &out, &stderr); code != agree.ExitUsage {
		t.Errorf("a file that is there: %d", code)
	}
	// A row wants the alert rules, and without them gives no verdict.
	out.Reset()
	stderr.Reset()
	file = filepath.Join(t.TempDir(), "row.json")
	code = TellRow(1, []string{dir}, "", file, &out, &stderr)
	if _, err := os.Stat(file); code != agree.ExitUsage || err == nil || out.String() != "" ||
		!strings.Contains(stderr.String(), "the folder of the pinned chart") {
		t.Errorf("without rules: %d, %v, %q", code, err, stderr.String())
	}
	code = TellRow(1, []string{dir}, rules, file, &out, &stderr)
	if code != agree.ExitRefused || out.String() != "cluster, row 1, all variants: refused, see "+file+"\n" {
		t.Errorf("%d, %q", code, out.String())
	}
	var row Row
	data, err = os.ReadFile(file)
	check(t, err)
	if err := json.Unmarshal(data, &row); err != nil || row.Accepted || len(row.Runs) != 1 {
		t.Errorf("%v: %.300s", err, data)
	}
	out.Reset()
	// want.json says what it likes, and the line on the screen does not repeat it.
	check(t, os.WriteFile(filepath.Join(dir, "want.json"), []byte(`{"cluster":true,"variant":"no: SECRET"}`), 0o600))
	file = filepath.Join(t.TempDir(), "bad.json")
	if code := TellRun(dir, file, &out, &stderr); code != agree.ExitRefused ||
		out.String() != "cluster, row 0, unknown variant: refused, see "+file+"\n" {
		t.Errorf("%d, %q", code, out.String())
	}
}
