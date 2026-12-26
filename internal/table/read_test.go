package table

// Which folders are judged, and what stops the table.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// folders makes a folder with a want.json for every run of the sets, and nothing else in them.
func folders(t *testing.T, sets []Set) []string {
	t.Helper()
	var dirs []string
	for _, set := range sets {
		for _, run := range set.Runs {
			dir := filepath.Join(t.TempDir(), run.ID)
			text := `{"row":` + strconv.Itoa(set.Row.Number) + `,"variant":"` + string(run.Variant) +
				`","run":"` + run.ID + `"}`
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "want.json"), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// asMade judges a folder by looking its name up in the sets, in the order the folders are given.
func asMade(sets []Set) judge {
	return func(row rows.Row, dirs []string) Set {
		got := Set{Row: row, Blocking: sets[row.Number-1].Blocking}
		for _, dir := range dirs {
			for _, run := range sets[row.Number-1].Runs {
				if run.ID == filepath.Base(dir) {
					got.Runs = append(got.Runs, run)
				}
			}
		}
		// Not the order of the table: collect has to sort them.
		slices.Reverse(got.Runs)
		return got
	}
}

func TestEveryFolderGoesToItsRow(t *testing.T) {
	t.Parallel()
	made := nineRows()
	dirs := folders(t, made)
	sets, err := collect(dirs, asMade(made))
	if err != nil {
		t.Fatal(err)
	}
	first := table(t, sets, nil)
	slices.Reverse(dirs)
	again, err := collect(dirs, asMade(made))
	if err != nil {
		t.Fatal(err)
	}
	if first != table(t, again, nil) || first != table(t, made, nil) {
		t.Error("the order of the folders changes the table")
	}
}

func TestReadingRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		damage func([]Set, []string) []string
		want   string
	}{
		"a row left out": {func(_ []Set, d []string) []string { return slices.Delete(d, 36, 45) },
			"row 5 has 0 runs, want 9"},
		"two rows left out": {func(_ []Set, d []string) []string { return d[18:] }, "row 2 has 0 runs, want 9"},
		"a run left out":    {func(_ []Set, d []string) []string { return d[1:] }, "row 1 has 8 runs, want 9"},
		"a run too many":    {func(_ []Set, d []string) []string { return append(d, d[80]) }, "row 9 has 10 runs, want 9"},
		"a folder of no row": {func(_ []Set, d []string) []string { return append(d, "!nowhere") },
			"!nowhere: want.json names no row"},
		"one run ID in two rows": {func(s []Set, d []string) []string {
			s[3].Runs[6].ID = s[2].Runs[6].ID
			// asMade looks a folder up by its name, so the folder of row 4 takes the ID too.
			old := d[33]
			d[33] = filepath.Join(filepath.Dir(old), s[2].Runs[6].ID)
			if err := os.Rename(old, d[33]); err != nil {
				panic(err)
			}
			return d
		}, `rows 3 and 4 both have a run with ID "r3-clean-1"`},
		"one change in two rows": {func(s []Set, d []string) []string {
			s[5].Runs[0].ChangedAt = s[2].Runs[8].ChangedAt
			return d
		}, "rows 3 and 6 each have a run that changed ghost in the same microsecond"},
		"a refused set": {func(s []Set, d []string) []string {
			s[2].Blocking = []string{"x: question 1 is no", "y"}
			return d
		}, "row 3: verdict agree refuses these runs, 2 reasons"},
		"a set refused for one reason": {func(s []Set, d []string) []string {
			s[6].Blocking = []string{"x: question 1 is no"}
			return d
		}, "row 7: verdict agree refuses these runs, 1 reasons"},
		"another commit": {func(s []Set, d []string) []string {
			s[8].Runs[4].Commit = "beef"
			return d
		}, `want one commit in all rows, got ["beef" "c0ffee"]`},
		"another version": {func(s []Set, d []string) []string {
			s[8].Runs[4].Kubernetes = "v1.38.0"
			return d
		}, `want one Kubernetes version in all runs, got ["v1.37.0" "v1.38.0"]`},
		"no version": {func(s []Set, d []string) []string {
			s[0].Runs[0].Kubernetes = ""
			return d
		}, `want one Kubernetes version in all runs, got ["" "v1.37.0"]`},
	} {
		made := nineRows()
		dirs := c.damage(made, folders(t, made))
		sets, err := collect(dirs, asMade(made))
		if err == nil || sets != nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		} else if strings.HasPrefix(name, "a folder") && strings.Contains(err.Error(), "runs") {
			t.Errorf("%s: the folders behind it were left out: %v", name, err)
		} else if strings.Contains(err.Error(), "question 1") {
			t.Errorf("%s: the error tells an answer: %v", name, err)
		}
	}
}

// An entry says that the alerts of a metric were looked up, and the table then says "none".
func TestAlertsAreLookedUpOnlyInARulesFolder(t *testing.T) {
	t.Parallel()
	found := []noticed.Row{signal(noticed.Metric, "a_total", 3, 0, 0), signal(noticed.LogLine, "E a", 3, 0, 0)}
	if got := alertsOf(found, "", noticed.Rules{}); len(got) != 0 {
		t.Errorf("no folder: %v", got)
	}
	got := alertsOf(found, "rules", noticed.Rules{})
	if names, ok := got["a_total"]; !ok || len(names) != 0 || len(got) != 1 {
		t.Errorf("a folder: %v", got)
	}
}

// madeRow1 is nine good folders of row 1, made by a test of package agree.
func madeRow1(t *testing.T) []string {
	t.Helper()
	out := t.TempDir()
	make := exec.Command("go", "test", "-trimpath", "-count=1", "-tags", "madeevidence",
		"-run", "^TestWriteMadeRuns$", "../agree")
	make.Env = append(os.Environ(), "MADE_RUNS="+out, "MADE_ROW=1")
	if said, err := make.CombinedOutput(); err != nil {
		t.Fatalf("making the runs of row 1: %v\n%s", err, said)
	}
	dirs, err := filepath.Glob(filepath.Join(out, "*-*"))
	if err != nil || len(dirs) != 9 {
		t.Fatalf("%q %v", dirs, err)
	}
	return dirs
}

// Folders written by the writers of the other packages are judged from end to end. They are of one
// row, so the table stops at row 2.
func TestTheMadeRunsOfRow1(t *testing.T) {
	t.Parallel()
	dirs := madeRow1(t)
	if _, err := Read(dirs[:8], ""); err == nil || !strings.Contains(err.Error(), "row 1 has 8 runs") {
		t.Error(err)
	}
	alerts := t.TempDir()
	rule := "    - alert: Mismatch\n      expr: increase(mismatch_total[5m]) > 0\n"
	if err := os.WriteFile(filepath.Join(alerts, "a.yaml"), []byte(rule), 0o600); err != nil {
		t.Fatal(err)
	}
	set := judged(alerts)(rows.All()[0], dirs)
	if len(set.Blocking) != 0 || len(set.Runs) != 9 || len(set.Signals) != 2 {
		t.Fatalf("%q %d runs %v", set.Blocking, len(set.Runs), set.Signals)
	}
	if got := set.Alerts["mismatch_total"]; !slices.Equal(got, []string{"Mismatch"}) ||
		len(set.Alerts) != 1 {
		t.Errorf("alerts %v", set.Alerts)
	}
	first := set.Runs[0]
	if first.Variant != fired.Break || first.ID != "row1-0" || first.Kubernetes != "v1.37.0" {
		t.Errorf("%+v", first)
	}
	// Judging takes the time here, once for each mutant too, and an empty folder is refused as well.
	none := []string{t.TempDir()}
	if one := judged("")(rows.All()[0], none); len(one.Blocking) == 0 || one.Signals != nil || len(one.Runs) != 1 {
		t.Errorf("one run: %q %v", one.Blocking, one.Signals)
	}
	if set := judged(t.TempDir())(rows.All()[0], none); !strings.Contains(strings.Join(set.Blocking, " "), "alert rule") {
		t.Errorf("a folder without alert rules: %q", set.Blocking)
	}
}
