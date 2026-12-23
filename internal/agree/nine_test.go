package agree

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var variants = []fired.Variant{fired.Break, fired.Twin, fired.Clean}

// nine writes three good runs of each variant. edit may change the one at index i first.
func nine(t *testing.T, edit func(i int, f *folder)) []string {
	t.Helper()
	var dirs []string
	for i := range allRuns {
		f := good(variants[i/runsPerVariant], "id"+string(rune('0'+i)))
		// No two real runs delete ghost in the same microsecond.
		f.editWrite(record.OpDelete, func(w *record.Write) { w.Start += int64(i) + 1 })
		if edit != nil {
			edit(i, f)
		}
		dirs = append(dirs, f.write(t))
	}
	return dirs
}

// only edits one of the nine.
func only(n int, edit func(*folder)) func(int, *folder) {
	return func(i int, f *folder) {
		if i == n {
			edit(f)
		}
	}
}

func wantReason(t *testing.T, a Agreement, want string) {
	t.Helper()
	has := func(reason string) bool { return strings.Contains(reason, want) }
	if !slices.ContainsFunc(a.Refusals, has) || a.ExitCode() != ExitRefused {
		t.Errorf("want a refusal with %q, got %q", want, a.Refusals)
	}
	if len(a.Noticed) > 0 || strings.Contains(a.String(), "who noticed:\n") {
		t.Errorf("a refused set gets no table of who noticed:\n%s", a)
	}
}

func TestNineGoodRunsAgree(t *testing.T) {
	t.Parallel()
	a := Agree(nine(t, nil), "")
	if len(a.Refusals) > 0 || a.ExitCode() != ExitOK {
		t.Fatalf("refused: %q", a.Refusals)
	}
	text := a.String()
	for _, want := range []string{"the nine runs agree", "who noticed",
		"metric mismatch_total: noticed: 3 of 3 breaks, 0 of 6 other runs",
		"log E checker.go:#] \"Cache consistency check failed\": noticed",
		"No folder of alert rules was given (-rules), so no alert was looked up.", "Gauges are not looked at"} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "requests_total:") {
		t.Errorf("a counter that grows in every run is not a signal:\n%s", text)
	}
}

func TestAlertsAreLookedUpInTheGivenFolder(t *testing.T) {
	t.Parallel()
	rules := t.TempDir()
	text := "    - alert: Mismatch\n      expr: increase(mismatch_total[5m]) > 0\n"
	check(t, os.WriteFile(filepath.Join(rules, "rules.yaml"), []byte(text), 0o600))
	dirs := nine(t, nil)
	a := Agree(dirs, rules)
	if got := a.String(); !strings.Contains(got, "alerts that name mismatch_total: Mismatch") ||
		strings.Contains(got, "no alert was looked up") {
		t.Errorf("%q\n%s", a.Refusals, got)
	}
	check(t, os.WriteFile(filepath.Join(rules, "rules.yaml"), []byte("    - alert: Other\n"), 0o600))
	if got := Agree(dirs, rules).String(); !strings.Contains(got, "no alert of these rules names mismatch_total") {
		t.Error(got)
	}
	wantReason(t, Agree(dirs, t.TempDir()), "no alert rule")
}

func TestAgreeRefusesAnotherNumberOfFolders(t *testing.T) {
	t.Parallel()
	dirs := nine(t, nil)
	wantReason(t, Agree(nil, ""), "want exactly 9 folders, got 0")
	wantReason(t, Agree(dirs[:8], ""), "want exactly 9 folders, got 8")
	wantReason(t, Agree(dirs[:8], ""), "want 3 clean runs, got 2")
	wantReason(t, Agree(append(dirs, dirs[0]), ""), "got 10")
}

func TestAgreeRefusesOneFolderGivenTwice(t *testing.T) {
	t.Parallel()
	dirs := nine(t, nil)
	other := filepath.Join(t.TempDir(), "another-name")
	check(t, os.Symlink(dirs[0], other))
	dirs[1] = other
	wantReason(t, Agree(dirs, ""), `have the same run ID "id0"`)
}

func TestAgreeRefuses(t *testing.T) {
	t.Parallel()
	setCommit := func(value string) func(*folder) {
		return func(f *folder) {
			f.logA.Run.Commit, f.logB.Run.Commit, f.savedRun.Commit = value, value, value
			f.observation.Run.Commit, f.metrics.Run.Commit = value, value
		}
	}
	everyRun := func(edit func(*folder)) func(int, *folder) {
		return func(_ int, f *folder) { edit(f) }
	}
	// keepCompactions leaves the first n of the three in the log of B.
	keepCompactions := func(n int) func(*folder) {
		return func(f *folder) { f.logB.Lines = f.logB.Lines[:3+4*n] }
	}
	cases := []struct {
		name, want string
		edit       func(int, *folder)
	}{
		{"one double ID", "same run ID", only(4, func(f *folder) { *f = *good(fired.Twin, "id3") })},
		{"two commits", "want one commit", only(8, setCommit("fedcba"))},
		{"two commits in one run", "want one commit", only(8, func(f *folder) { f.metrics.Run.Commit = "fedcba" })},
		{"another commit in the saved run", "want one commit",
			only(8, func(f *folder) { f.savedRun.Commit = "fedcba" })},
		{"unknown commit", `from commit "unknown"`, everyRun(setCommit("unknown"))},
		{"changed code", "without changes", everyRun(setCommit(commit + "-modified"))},
		{"a short run", "between the delete and the restart, want 20m0s", only(6, func(f *folder) {
			f.observation = observation(fired.Clean, "id6", 1239)
			f.metrics, f.log1 = signals(fired.Clean, "id6", 1239)
			f.log2 = startedAt(1239)
		})},
		{"one clean-up", "1 successful Compact calls there", only(0, keepCompactions(1))},
		{"no clean-up", "0 successful Compact calls there", only(0, keepCompactions(0))},
		{"clean-ups too close", "about 5 minutes apart", only(3, func(f *folder) {
			f.logB.Lines = append(f.logB.Lines[:3], append(compaction(2, 310), compaction(3, 315)...)...)
		})},
		{"clean-ups too far apart", "about 5 minutes apart", only(3, func(f *folder) {
			f.logB.Lines = append(f.logB.Lines[:3], append(compaction(2, 310), compaction(3, 910)...)...)
		})},
		{"clean-ups after the restart", "1 successful Compact calls there", only(0, func(f *folder) {
			keepCompactions(1)(f)
			f.logB.Lines = append(f.logB.Lines, append(compaction(3, 1300), compaction(4, 1600)...)...)
		})},
		{"a failed clean-up", "about 5 minutes apart", only(3, func(f *folder) {
			keepCompactions(2)(f)
			last := f.logB.Lines[len(f.logB.Lines)-1].(record.Close)
			last.Status = "Unavailable"
			f.logB.Lines[len(f.logB.Lines)-1] = last
		})},
		{"a twin with a no", "three times yes", only(3, func(f *folder) { f.listsShowGhost(at(45), at(3000)) })},
		{"a metrics hole", "who noticed", only(7, func(f *folder) { f.metrics.Lines = f.metrics.Lines[:3] })},
		{"a run with no restart", "cannot measure the run", only(2, func(f *folder) {
			f.without(func(l record.ObservationLine) bool { _, ok := l.(record.Restart); return ok })
		})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			wantReason(t, Agree(nine(t, c.edit), ""), c.want)
		})
	}
}

func TestAgreeGivesEveryReason(t *testing.T) {
	t.Parallel()
	dirs := nine(t, only(8, func(f *folder) { f.metrics.Run.Commit = "fedcba" }))
	check(t, os.Remove(filepath.Join(dirs[0], "want.json")))
	check(t, os.Remove(filepath.Join(dirs[4], "b", "metrics.jsonl")))
	a := Agree(dirs, "")
	for _, want := range []string{"want.json", "b/metrics.jsonl: the file is missing", "want one commit",
		"want 3 break runs, got 2"} {
		wantReason(t, a, want)
	}
}

// A break that heals in another way is still a good break, but the three do not agree.
func TestRunsOfOneVariantThatDiffer(t *testing.T) {
	t.Parallel()
	dirs := nine(t, only(1, func(f *folder) {
		// The list is still wrong after the restart.
		f.listsShowGhost(at(f.restartSecond), at(3000))
	}))
	if run := Judge(dirs[1]); len(run.Refusals) > 0 || !strings.Contains(run.String(), "not healed") {
		t.Fatalf("want a good break that never healed: %q\n%s", run.Refusals, run.String())
	}
	a := Agree(dirs, "")
	wantReason(t, a, "the break runs disagree")
	if len(a.Refusals) != 1 || strings.Count(a.Refusals[0], "answers no/no/no") != 3 {
		t.Errorf("want one reason that lists all three: %q", a.Refusals)
	}
}
