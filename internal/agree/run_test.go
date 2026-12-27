package agree

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.etcd.io/etcd/tests/v3/robustness/model"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestGoodRunsAreAccepted(t *testing.T) {
	t.Parallel()
	cases := map[fired.Variant]struct{ etcd, answers, healed string }{
		fired.Break: {"Reliable", "no/no/no", "by the restart"},
		fired.Twin:  {"pass", "yes/yes/yes", ""},
		fired.Clean: {"pass", "yes/yes/yes", ""},
	}
	for variant, want := range cases {
		run := Judge(good(variant, "id1").write(t))
		if len(run.Refusals) > 0 || run.ExitCode() != ExitOK {
			t.Fatalf("%s: refused: %q", variant, run.Refusals)
		}
		a := run.answers
		got := a.Confirmed.Verdict.String() + "/" + a.Agreement.Verdict.String() + "/" + a.InOrder.Verdict.String()
		if run.etcd.Name != want.etcd || got != want.answers || a.Healed.How != want.healed {
			t.Errorf("%s: got %s, %s, healed %q", variant, run.etcd.Name, got, a.Healed.How)
		}
	}
}

func TestWhatRunPrints(t *testing.T) {
	t.Parallel()
	text := Judge(good(fired.Break, "id1").write(t)).String()
	// The reasons in full: the table does not have them, so no other check compares them.
	for _, want := range []string{"row 1, break", "run id1, commit " + commit, "name: Reliable",
		"question 1: no: a list at 1798030845020000 shows ghost at version 11\n",
		"question 2: no: in round 6 get shows map[keep:13] and list map[ghost:11 keep:13]\n",
		"question 3: no: change 1 of the watch is MODIFIED keep at version 13, at 1798030841000000: not the next write\n",
		"healed by the restart", "accepted",
		"0s  delete confirmed", "0s  first seen by minus", "0s  hidden by minus",
		"first wrong answer: a list shows ghost", "last wrong answer", "4m30.1s  history clean-up",
		"20m1s  restart of the API server", "first right list after the restart"} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in:\n%s", want, text)
		}
	}
	// An answer that overlaps a write may show either state.
	if twin := Judge(good(fired.Twin, "id1").write(t)).String(); strings.Contains(twin, "wrong answer") {
		t.Errorf("a good twin has no wrong answer:\n%s", twin)
	}
	clean := Judge(good(fired.Clean, "id1").write(t)).String()
	for _, want := range []string{"delivered to a watch", "nothing to heal"} {
		if !strings.Contains(clean, want) {
			t.Errorf("want %q in:\n%s", want, clean)
		}
	}
	if strings.Contains(clean, "wrong answer") {
		t.Errorf("a clean run has no wrong answer:\n%s", clean)
	}
}

func TestTimelineHasAtMost20Lines(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	for i := range 500 {
		f.logB.Lines = append(f.logB.Lines, compaction(100+i, 50+float64(i))...)
	}
	run := Judge(f.write(t))
	if len(run.Refusals) > 0 || len(run.timeline) > 20 {
		t.Fatalf("%d lines, %q", len(run.timeline), run.Refusals)
	}
	if text := run.String(); !strings.Contains(text, "and 493 more not shown") {
		t.Errorf("want the number of clean-ups left out:\n%s", text)
	}
}

func TestZippedFilesAreRead(t *testing.T) {
	t.Parallel()
	dir := good(fired.Break, "id1").write(t)
	for _, name := range []string{"a/minus.jsonl", "b/minus.jsonl", "b/observation.jsonl", "b/metrics.jsonl",
		"b/apiserver-1.log", "b/apiserver-2.log", "a/saved/requests.jsonl", "a/saved/result.json"} {
		zip(t, filepath.Join(dir, name))
	}
	if run := Judge(dir); len(run.Refusals) > 0 {
		t.Fatal(run.Refusals)
	}
}

// refused wants one of the reasons to hold want, and a run that exits 1.
func refused(t *testing.T, dir, want string) Run {
	t.Helper()
	run := Judge(dir)
	has := func(reason string) bool { return strings.Contains(reason, want) }
	if !slices.ContainsFunc(run.Refusals, has) || run.ExitCode() != ExitRefused {
		t.Errorf("want a refusal with %q, got %q", want, run.Refusals)
	}
	if !strings.Contains(run.String(), "refused: ") || strings.Contains(run.String(), "accepted") {
		t.Errorf("a refused run is printed as such:\n%s", run)
	}
	return run
}

func TestRunRefusesAFolderThatIsNotWhole(t *testing.T) {
	t.Parallel()
	remove := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { check(t, os.RemoveAll(filepath.Join(dir, name))) }
	}
	put := func(name, text string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			check(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
		}
	}
	cases := []struct {
		name, want string
		damage     func(*testing.T, string)
	}{
		{"no want.json", "want.json", remove("want.json")},
		{"no log of A", "a/minus.jsonl: the file is missing", remove("a/minus.jsonl")},
		{"no log of B", "b/minus.jsonl: the file is missing", remove("b/minus.jsonl")},
		{"no saved run", "a/saved", remove("a/saved")},
		{"no observation", "b/observation.jsonl: the file is missing", remove("b/observation.jsonl")},
		{"no metrics", "b/metrics.jsonl: the file is missing", remove("b/metrics.jsonl")},
		{"no first log", "b/apiserver-1.log: the file is missing", remove("b/apiserver-1.log")},
		{"no second log", "b/apiserver-2.log: the file is missing", remove("b/apiserver-2.log")},
		{"empty observation", "no end line", put("b/observation.jsonl", "")},
		{"empty metrics", "no end line", put("b/metrics.jsonl", "")},
		{"empty log", "b/apiserver-1.log: the file is empty", put("b/apiserver-1.log", "")},
		{"plain and zipped", "both plain and as .gz", put("b/metrics.jsonl.gz", "x")},
		{"saved twice", "both plain and as .gz", put("a/saved/result.json.gz", "x")},
		{"not gzip", "apiserver-2.log", func(t *testing.T, dir string) {
			remove("b/apiserver-2.log")(t, dir)
			put("b/apiserver-2.log.gz", "text")(t, dir)
		}},
		{"unknown field", `unknown field "x"`, put("want.json", `{"row":1,"variant":"break","run":"id1","x":1}`)},
		{"unknown row", "unknown row 10", put("want.json", `{"row":10,"variant":"break","run":"id1"}`)},
		{"another row", "a/minus.jsonl: the flag", put("want.json", `{"row":2,"variant":"break","run":"id1"}`)},
		{"unknown variant", `unknown variant "bad"`, put("want.json", `{"row":1,"variant":"bad","run":"id1"}`)},
		{"no run ID", "no run ID", put("want.json", `{"row":1,"variant":"break"}`)},
		{"not JSON", "want.json", put("want.json", "break")},
		{"another variant", "a/minus.jsonl: the flag", put("want.json", `{"row":1,"variant":"clean","run":"id1"}`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := good(fired.Break, "id1").write(t)
			c.damage(t, dir)
			if run := refused(t, dir, c.want); run.judged {
				t.Error("it must not be judged")
			}
		})
	}
}

// without drops the lines of the observation that match.
func (f *folder) without(match func(record.ObservationLine) bool) {
	f.observation.Lines = slices.DeleteFunc(f.observation.Lines, match)
}

func TestRunRefuses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		variant fired.Variant
		want    string
		edit    func(*folder)
	}{
		{"ID of the log of A", fired.Break, "run IDs differ", func(f *folder) { f.logA.Run.ID = "other" }},
		{"ID of the log of B", fired.Break, "run IDs differ", func(f *folder) { f.logB.Run.ID = "other" }},
		{"ID of the saved run", fired.Break, "run IDs differ", func(f *folder) { f.savedRun.ID = "other" }},
		{"ID of the observation", fired.Break, "run IDs differ", func(f *folder) { f.observation.Run.ID = "other" }},
		{"ID of the metrics", fired.Break, "run IDs differ", func(f *folder) { f.metrics.Run.ID = "other" }},
		{"B is the log of A", fired.Break, "it is of part A, not of part B", func(f *folder) { f.logB = f.logA }},
		{"the flag did not fire", fired.Break, "a/minus.jsonl: the flag", func(f *folder) {
			f.logA.Lines = minusLog(fired.Clean, "id1", "A").Lines
		}},
		{"the flag did not fire in B", fired.Break, "b/minus.jsonl: the flag", func(f *folder) {
			f.logB.Lines = minusLog(fired.Clean, "id1", "B").Lines
		}},
		{"wrong before the delete", fired.Break, "already wrong before the delete", func(f *folder) {
			list := f.observation.Lines[2].(record.Answer)
			list.Objects = objects("10", "")
			f.observation.Lines[2] = list
		}},
		{"a wrong watch before the delete", fired.Break, "which is not the next write", func(f *folder) {
			f.observation.Lines = slices.Insert(f.observation.Lines, 4,
				record.ObservationLine(event(1, record.TypeModified, "keep", "99", 7.5)))
		}},
		{"a wrong OPEN", fired.Break, "the watch began from a list", func(f *folder) {
			open := f.observation.Lines[3].(record.Watch)
			open.Objects = objects("10", "")
			f.observation.Lines[3] = open
		}},
		{"no delete", fired.Break, "ghost was never deleted", func(f *folder) {
			f.without(func(l record.ObservationLine) bool {
				w, ok := l.(record.Write)
				return ok && w.Op == record.OpDelete
			})
		}},
		{"a second change of ghost", fired.Break, "after the last write that row 1 has", func(f *folder) {
			f.observation.Lines = append(f.observation.Lines,
				write(record.OpUpdate, "ghost", "20", 1300, 1301))
		}},
		{"keep deleted", fired.Break, "keep was deleted", func(f *folder) {
			f.observation.Lines = append(f.observation.Lines, write(record.OpDelete, "keep", "", 1300, 1301))
		}},
		{"twin without a list", fired.Twin, "no list began between", func(f *folder) {
			f.without(func(l record.ObservationLine) bool {
				a, ok := l.(record.Answer)
				return ok && (a.Start == at(40.01) || a.Start == at(40.6))
			})
		}},
		{"twin whose delete never came", fired.Twin, "never arrived on the watch", func(f *folder) {
			f.without(func(l record.ObservationLine) bool {
				w, ok := l.(record.Watch)
				return ok && w.Type == record.TypeDeleted
			})
		}},
		{"etcd passes a break", fired.Break, `a break wants "Reliable"`, func(f *folder) {
			f.events = good(fired.Clean, "").events
		}},
		// ghost is missing from nothing, but one change comes twice: another promise is broken.
		{"etcd fails a break under another name", fired.Break, `a break wants "Reliable"`, func(f *folder) {
			f.events = func(e []model.WatchEvent) []model.WatchEvent { return slices.Insert(e, 1, e[1]) }
		}},
		{"etcd fails a clean run", fired.Clean, `a clean wants "pass"`, func(f *folder) {
			f.events = good(fired.Break, "").events
		}},
		{"a twin with a no", fired.Twin, "three times yes: question 1 is no", func(f *folder) { f.listsShowGhost(at(45), at(3000)) }},
		{"a break that shows nothing", fired.Break, "at least one question answered no", func(f *folder) {
			f.observation = observation(fired.Clean, "id1", f.restartSecond)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := good(c.variant, "id1")
			c.edit(f)
			run := refused(t, f.write(t), c.want)
			// Only what the verdicts themselves show is refused after judging.
			verdict := strings.HasPrefix(c.want, "a ") || strings.HasPrefix(c.want, "three ") ||
				strings.HasPrefix(c.want, "at least")
			if run.judged != verdict {
				t.Errorf("judged is %v, want %v", run.judged, verdict)
			}
		})
	}
}

// Issue 48: package fired accepts a break log whose only later message left just before the
// stream was cut, although the client may not have it. What the client saw refuses the run.
func cutRightAfter(log record.Log) record.Log {
	later := log.Lines[2].(record.Message)
	return record.Log{Run: log.Run, Lines: slices.Insert(log.Lines, 3,
		record.LogLine(record.Close{Stream: 1, Status: "Canceled", T: later.TOut + 90,
			Ending: &record.Ending{TIn: later.TOut + 90, StatusIn: "Canceled"}}))}
}

func TestBreakWhoseLaterMessageNeverReachedTheClientOfRunA(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.logA = cutRightAfter(f.logA)
	if _, err := fired.CheckRow(f.logA, rows.All()[0], fired.Break); err != nil {
		t.Fatalf("this test is about a log that fired accepts: %v", err)
	}
	// The client of run A got neither the delete nor the change after it.
	f.events = func(e []model.WatchEvent) []model.WatchEvent { return e[:2] }
	run := refused(t, f.write(t), `a break wants "Reliable"`)
	if run.etcd.Name != "pass" {
		t.Errorf("want etcd's checker to pass it, got %s", run.etcd.Name)
	}
}

func TestBreakWhoseLaterMessageNeverReachedTheClientOfRunB(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.logB = cutRightAfter(f.logB)
	if _, err := fired.CheckRow(f.logB, rows.All()[0], fired.Break); err != nil {
		t.Fatalf("this test is about a log that fired accepts: %v", err)
	}
	f.without(func(l record.ObservationLine) bool {
		w, ok := l.(record.Watch)
		return ok && w.Type == record.TypeModified
	})
	run := refused(t, f.write(t), "a break wants every question judged: question 3 is cannot judge")
	if run.answers.Confirmed.Verdict != questions.No {
		t.Errorf("the other questions still say no, got %+v", run.answers)
	}
}
