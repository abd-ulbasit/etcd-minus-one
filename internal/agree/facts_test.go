package agree

// What the table takes from a verdict.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// version adds what the API server says it is, as the metric kubernetes_build_info does.
func version(f *folder, values ...string) {
	for _, v := range values {
		f.metrics.Lines = append(f.metrics.Lines, record.Metric{T: at(1), Name: "kubernetes_build_info",
			Labels: `compiler="gc",git_version="` + v + `",major="1"`, Value: "1"})
	}
}

func TestFactsOfARun(t *testing.T) {
	t.Parallel()
	a := Agree(nine(t, func(_ int, f *folder) { version(f, "v1.37.0", "v1.37.0") }), "")
	broken, clean := a.Runs[0].Facts(), a.Runs[8].Facts()
	if broken.ID != "id0" || broken.Variant != fired.Break || broken.Commit != commit ||
		broken.Kubernetes != "v1.37.0" || broken.Change != record.OpDelete || broken.ChangedAt != at(39)+1 {
		t.Errorf("%+v", broken)
	}
	if broken.Checker.Name != "Reliable" || len(broken.Answers) != 3 ||
		broken.Answers[0].Verdict != questions.No || broken.Healed.How != questions.ByRestart {
		t.Errorf("%+v", broken)
	}
	// From the confirmed delete at second 40 to the first round after the restart at second 1241.
	if broken.After < 20*time.Minute || broken.After > 21*time.Minute {
		t.Errorf("healed after %s", broken.After)
	}
	if clean.Variant != fired.Clean || clean.Answers[0].Verdict != questions.Yes || clean.After != 0 {
		t.Errorf("%+v", clean)
	}
	if broken.Outcome == clean.Outcome || broken.Outcome != outcomeOf(a.Runs[1]) {
		t.Errorf("outcomes %q and %q", broken.Outcome, clean.Outcome)
	}
}

func TestFactsSayEveryVersionARunNames(t *testing.T) {
	t.Parallel()
	for want, values := range map[string][]string{"": nil, "v1.37.0 and v1.38.0": {"v1.37.0", "v1.38.0", "v1.37.0"}} {
		f := good(fired.Clean, "id1")
		version(f, values...)
		// Neither another metric with such a label nor this one without it names a version.
		f.metrics.Lines = append(f.metrics.Lines,
			record.Metric{T: at(1), Name: "other_info", Labels: `git_version="v9"`, Value: "1"},
			record.Metric{T: at(1), Name: "kubernetes_build_info", Labels: `major="1"`, Value: "1"})
		if got := Judge(f.write(t)).Facts().Kubernetes; got != want {
			t.Errorf("%q: got %q", values, got)
		}
	}
}

// A set that differs between runs, or whose twin answers no, is one a table may show run by run.
// Every other reason to refuse is not.
func TestBlockingLeavesOutOnlyWhatATableCanShow(t *testing.T) {
	t.Parallel()
	twinNo := func(f *folder) { f.listsShowGhost(at(45), at(3000)) }
	differs := Agree(nine(t, only(1, func(f *folder) { f.listsShowGhost(at(f.restartSecond), at(3000)) })), "")
	if len(differs.Refusals) == 0 || len(differs.Blocking()) != 0 {
		t.Errorf("runs that disagree: %q, blocking %q", differs.Refusals, differs.Blocking())
	}
	slow := Agree(nine(t, only(3, twinNo)), "")
	if len(slow.Refusals) == 0 || len(slow.Blocking()) != 0 {
		t.Errorf("a twin with a no: %q, blocking %q", slow.Refusals, slow.Blocking())
	}
	short := Agree(nine(t, nil)[:8], "")
	if !slices.Equal(short.Blocking(), short.Refusals) || len(short.Refusals) == 0 {
		t.Errorf("eight runs: blocking %q", short.Blocking())
	}
	both := Agree(nine(t, func(i int, f *folder) {
		if i == 3 {
			twinNo(f)
		}
		if i == 8 {
			f.metrics.Run.Commit = "fedcba"
		}
	}), "")
	if got := both.Blocking(); len(got) != 1 || !strings.Contains(got[0], "want one commit") {
		t.Errorf("blocking %q of %q", got, both.Refusals)
	}
	// The no of a twin does not take its other reasons with it: here run A does not pass etcd's checker.
	unproven := Agree(nine(t, only(3, func(f *folder) {
		twinNo(f)
		f.events = func(e []model.WatchEvent) []model.WatchEvent { return slices.Delete(e, 2, 3) }
	})), "")
	if got := unproven.Blocking(); len(got) != 1 || !strings.Contains(got[0], `a twin wants "pass"`) {
		t.Errorf("blocking %q of %q", got, unproven.Refusals)
	}
}

// A twin that could not be judged proves nothing, and a clean run has to be all yes: neither is slowness.
func TestOnlyANoOfATwinCanBeShown(t *testing.T) {
	t.Parallel()
	no := questions.Result{Verdict: questions.No, Reason: "n"}
	cannot := questions.Result{Verdict: questions.CannotJudge, Reason: "c"}
	for _, c := range []struct {
		variant fired.Variant
		answer  questions.Result
		slow    int
	}{{fired.Twin, no, 1}, {fired.Twin, cannot, 0}, {fired.Clean, no, 0}, {fired.Break, cannot, 0}} {
		yes := questions.Result{Verdict: questions.Yes}
		f := readFolder(good(c.variant, "id1").write(t))
		etcd := Judge(f.Dir).etcd
		refusals, slow := mustBe(f, etcd, questions.Report{Confirmed: c.answer, Agreement: yes, InOrder: yes})
		if len(slow) != c.slow || len(refusals) == 0 {
			t.Errorf("%s %s: refusals %q, slowness %q", c.variant, c.answer.Verdict, refusals, slow)
		}
	}
}

// The signals are compared also when the runs disagree, so that a row shown run by run still says
// who noticed.
func TestComparedForASetThatIsRefused(t *testing.T) {
	t.Parallel()
	a := Agree(nine(t, only(1, func(f *folder) { f.listsShowGhost(at(f.restartSecond), at(3000)) })), "")
	if len(a.Noticed) != 0 {
		t.Fatal("verdict agree prints no table for a refused set")
	}
	found, _, err := a.Compared("")
	if err != nil || len(found) != 2 || !found[0].Noticed() {
		t.Errorf("%v %v", found, err)
	}
	if _, _, err := a.Compared(t.TempDir()); err == nil {
		t.Error("a folder without rules passed")
	}
	if _, _, err := Agree(nine(t, nil)[:8], "").Compared(""); err == nil {
		t.Error("eight runs were compared")
	}
	// What a twin or a clean run raises too is not noticed.
	raised := Agree(nine(t, func(i int, f *folder) {
		if i == 3 || i == 7 || i == 8 {
			f.metrics, f.log1 = signals(fired.Break, "id"+string(rune('0'+i)), f.restartSecond)
		}
	}), "")
	found, _, err = raised.Compared("")
	if err != nil || len(found) != 2 {
		t.Fatalf("%q: %v %v", raised.Blocking(), found, err)
	}
	for _, row := range found {
		if row.Twins != 1 || row.Clean != 2 || row.Noticed() {
			t.Errorf("%v", row)
		}
	}
	blind := nine(t, only(7, func(f *folder) { f.metrics.Lines = f.metrics.Lines[:3] }))
	if _, _, err := Agree(blind, "").Compared(""); err == nil || !strings.Contains(err.Error(), "who noticed") {
		t.Errorf("a run whose signals cannot be read: %v", err)
	}
}
