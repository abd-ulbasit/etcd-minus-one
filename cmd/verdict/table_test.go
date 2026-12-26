package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/table"
)

// row1 is nine good folders of row 1, made by a test of package agree.
func row1(t *testing.T) []string {
	t.Helper()
	out := t.TempDir()
	make := exec.Command("go", "test", "-trimpath", "-count=1", "-tags", "madeevidence",
		"-run", "^TestWriteMadeRuns$", "../../internal/agree")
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

// madeRuns stands for the judging of 81 folders: nine good rows, of which the first counting ones have
// a no to question 1 in all breaks. Row 1 raised a metric, and its alerts are looked up where the
// command says.
func madeRuns(counting int) reader {
	return func(_ []string, rulesDir string) ([]table.Set, error) {
		var sets []table.Set
		for _, row := range rows.All() {
			set := table.Set{Row: row}
			for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
				answers := []questions.Result{{Verdict: questions.Yes}, {Verdict: questions.Yes}, {Verdict: questions.Yes}}
				if variant == fired.Break && row.Number <= counting {
					answers[0].Verdict = questions.No
				}
				for range 3 {
					set.Runs = append(set.Runs, agree.Facts{Variant: variant, Answers: answers})
				}
			}
			sets = append(sets, set)
		}
		sets[0].Signals = []noticed.Row{{Signal: noticed.Signal{Kind: noticed.Metric, Name: "mismatch_total"},
			Breaks: 3}}
		if rulesDir != "" {
			rules, err := noticed.ReadRules(rulesDir)
			if err != nil {
				return nil, err
			}
			sets[0].Alerts = map[string][]string{"mismatch_total": rules.Naming("mismatch_total")}
		}
		return sets, nil
	}
}

func TestTableLooksUpTheAlertsOfTheRulesItIsGiven(t *testing.T) {
	dir := t.TempDir()
	rule := "    - alert: Mismatch\n      expr: increase(mismatch_total[5m]) > 0\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(rule), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "TABLE.md")
	var said strings.Builder
	if code := writeTable(madeRuns(0), []string{"-rules", dir, "-o", file, "a"}, &said); code != agree.ExitOK {
		t.Fatalf("exit %d: %s", code, said.String())
	}
	text, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(text), "metrics: mismatch_total; alerts: Mismatch |") {
		t.Errorf("%v:\n%s", err, text)
	}
}

// This line decides whether the project goes on, so the whole of it is held, and where it goes.
func TestStopRuleAnswersOnStandardOutput(t *testing.T) {
	for counting, want := range map[int]string{3: "fewer than 4 rows can count\n", 4: "at least 4 rows can count\n"} {
		var out, errors strings.Builder
		code := stopRule(madeRuns(counting), []string{"a"}, &out, &errors)
		if code != agree.ExitOK || out.String() != want || errors.Len() > 0 {
			t.Errorf("%d rows: exit %d, %q, %q", counting, code, out.String(), errors.String())
		}
	}
}

// A refusal of the judge is passed on by both commands: nothing is printed, and the old table stays.
func TestBothCommandsPassOnARefusal(t *testing.T) {
	// A slow twin of row 4, for which no reason is written.
	slow := func(dirs []string, rulesDir string) ([]table.Set, error) {
		sets, err := madeRuns(0)(dirs, rulesDir)
		if err == nil {
			sets[3].Runs[3].Answers = []questions.Result{{Verdict: questions.No}}
		}
		return sets, err
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("- alert: A\n  expr: up\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "TABLE.md")
	if err := os.WriteFile(file, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	var said strings.Builder
	code := writeTable(slow, []string{"-rules", dir, "-o", file, "a"}, &said)
	if text, err := os.ReadFile(file); code != agree.ExitRefused || err != nil || string(text) != "old" ||
		!strings.Contains(said.String(), "no table was written") {
		t.Errorf("table: exit %d, %q %v: %s", code, text, err, said.String())
	}
	var out, errors strings.Builder
	code = stopRule(slow, []string{"a"}, &out, &errors)
	if code != agree.ExitRefused || out.Len() > 0 ||
		errors.String() != "cannot tell: verdict table writes no table from these runs, and says why\n" {
		t.Errorf("stop-rule: exit %d, %q, %q", code, out.String(), errors.String())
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
