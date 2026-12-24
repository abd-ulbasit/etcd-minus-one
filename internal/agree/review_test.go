package agree

// One test for each way a review found to make a wrong result look right.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// add puts lines into the observation, before the line at index i.
func (f *folder) add(i int, lines ...record.ObservationLine) {
	f.observation.Lines = slices.Insert(f.observation.Lines, i, lines...)
}

// quietAfterDelete is a break in whose observation nothing is wrong after the delete, so that
// only something before the delete can give it its no.
func quietAfterDelete(f *folder) {
	f.observation = observation(fired.Clean, f.observation.Run.ID, f.restartSecond)
}

// An event repeated before the delete is wrong although somebody wrote that version. Line 4 is
// right after the OPEN.
var repeated = map[string]record.Watch{
	"a create from before the watch":  event(1, record.TypeAdded, "ghost", "11", 7.5),
	"an update from before the watch": event(1, record.TypeModified, "keep", "10", 7.5),
	"an event of the second watch":    event(2, record.TypeAdded, "keep", "10", 7.5),
}

func TestRepeatedEventBeforeTheDelete(t *testing.T) {
	t.Parallel()
	for name, extra := range repeated {
		f := good(fired.Break, "id1")
		quietAfterDelete(f)
		f.add(4, extra)
		if run := refused(t, f.write(t), "already wrong before the delete: the watch shows"); run.judged {
			t.Errorf("%s: it must not be judged", name)
		}
	}
	edit := func(i int, f *folder) {
		if i < runsPerVariant {
			quietAfterDelete(f)
			f.add(4, repeated["a create from before the watch"])
		}
	}
	wantReason(t, Agree(nine(t, edit), ""), "already wrong before the delete")
}

// Each of these is close to the next write, and is not it.
func TestEventThatNoWriteMadeBeforeTheDelete(t *testing.T) {
	t.Parallel()
	made := write(record.OpUpdate, "keep", "14", 7.2, 7.4)
	for name, shown := range map[string]record.Watch{
		"before its write began": event(1, record.TypeModified, "keep", "14", 7.1),
		"on the second watch":    event(2, record.TypeModified, "keep", "14", 8.7),
		"with another version":   event(1, record.TypeModified, "keep", "15", 8.7),
		"with another type":      event(1, record.TypeAdded, "keep", "14", 8.7),
	} {
		f := good(fired.Clean, "id1")
		f.add(4, made, shown)
		deleted, _ := ghostDelete(f.observation)
		if wrongEvents(f.observation, deleted) == "" {
			t.Errorf("%s: nothing was said", name)
		}
	}
}

// A write made while the watch was open may be shown, once.
func TestEventOfAWriteMadeBeforeTheDelete(t *testing.T) {
	t.Parallel()
	added := event(1, record.TypeModified, "keep", "14", 8.7)
	lines := []record.ObservationLine{write(record.OpUpdate, "keep", "14", 7.2, 7.4), added}
	f := good(fired.Clean, "id1")
	f.add(4, lines...)
	deleted, _ := ghostDelete(f.observation)
	if reason := wrongEvents(f.observation, deleted); reason != "" {
		t.Errorf("shown once: %s", reason)
	}
	f.add(6, added)
	if wrongEvents(f.observation, deleted) == "" {
		t.Error("shown twice, and nothing was said")
	}
}

func TestTwinAndCleanWithAQuestionThatCannotBeJudged(t *testing.T) {
	t.Parallel()
	for _, variant := range []fired.Variant{fired.Twin, fired.Clean} {
		f := good(variant, "id1")
		f.without(func(l record.ObservationLine) bool {
			w, ok := l.(record.Watch)
			return ok && w.Type == record.TypeModified
		})
		refused(t, f.write(t), "three times yes: question 3 is cannot judge")
	}
}

// Each of the four things that must be the same, alone.
func TestEveryPartOfTheOutcomeIsCompared(t *testing.T) {
	t.Parallel()
	base := func() Run {
		yes := questions.Result{Verdict: questions.Yes}
		return Run{judged: true, files: &files{Folder: &runfolder.Folder{Variant: fired.Break}},
			answers: questions.Report{Confirmed: yes, Agreement: yes, InOrder: yes}}
	}
	edits := map[string]func(*Run){
		"name":       func(r *Run) { r.etcd.Name = "other" },
		"question 1": func(r *Run) { r.answers.Confirmed.Verdict = questions.No },
		"question 2": func(r *Run) { r.answers.Agreement.Verdict = questions.No },
		"question 3": func(r *Run) { r.answers.InOrder.Verdict = questions.No },
		"healing":    func(r *Run) { r.answers.Healed.How = questions.Never },
	}
	for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
		for name, edit := range edits {
			runs := []Run{base(), base(), base()}
			for i := range runs {
				runs[i].files.Variant = variant
			}
			edit(&runs[2])
			a := Agreement{Runs: runs}
			a.checkSame()
			if len(a.Refusals) != 1 {
				t.Errorf("%s: %s differs: got %q", variant, name, a.Refusals)
			}
		}
	}
}

// cleanupsAt replaces the three clean-ups of the log of B.
func cleanupsAt(times ...float64) func(*folder) {
	return func(f *folder) {
		f.logB.Lines = f.logB.Lines[:3]
		for i, t := range times {
			f.logB.Lines = append(f.logB.Lines, compaction(i+2, t)...)
		}
	}
}

func TestBoundsOfTheCleanups(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		edit   func(*folder)
		enough bool
	}{
		{"4m55s", cleanupsAt(310, 605), true},
		{"just under 4m55s", cleanupsAt(310, 604.999), false},
		{"every 2m30s", cleanupsAt(310, 460, 610), false},
		{"6m", cleanupsAt(310, 670), true},
		{"just over 6m", cleanupsAt(310, 670.001), false},
		{"one before the delete and one after", cleanupsAt(10, 310), false},
	}
	for _, c := range cases {
		f := good(fired.Clean, "id1")
		c.edit(f)
		var a Agreement
		a.checkLength(Judge(f.write(t)))
		if (len(a.Refusals) == 0) != c.enough {
			t.Errorf("%s: got %q", c.name, a.Refusals)
		}
	}
}

func TestWrongGetBeforeTheDelete(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	get := f.observation.Lines[4].(record.Answer)
	get.Objects = objects("9", "")
	f.observation.Lines[4] = get
	refused(t, f.write(t), "already wrong before the delete: a get shows keep at version 9")
}

// Only a list that was answered and began after the delete was confirmed counts.
func TestTwinNeedsAListWhileLate(t *testing.T) {
	t.Parallel()
	late := func(a record.Answer) bool { return a.Start == at(40.01) || a.Start == at(40.6) }
	failed := listAt(0, 40.01, record.Objects{})
	failed.OK, failed.Error = false, "context deadline exceeded"
	for name, instead := range map[string]record.Answer{
		"a get": {Start: at(40.01), End: at(40.02), How: record.HowGet, Name: "ghost", OK: true},
		"a list that began before the delete was confirmed": listAt(0, 39.5, objects("10", "")),
		"a list that failed": failed,
	} {
		f := good(fired.Twin, "id1")
		f.without(func(l record.ObservationLine) bool { a, ok := l.(record.Answer); return ok && late(a) })
		at := slices.IndexFunc(f.observation.Lines, func(l record.ObservationLine) bool {
			w, ok := l.(record.Write)
			return ok && w.Op == record.OpDelete
		})
		f.add(at+1, instead)
		if run := refused(t, f.write(t), "no list began between"); run.judged {
			t.Errorf("%s: it must not be judged", name)
		}
	}
}

// A request that failed showed nothing. The reason says that it failed, not what it showed.
func TestFailedRequestIsNotAWrongAnswer(t *testing.T) {
	t.Parallel()
	failed := func(start float64) record.Answer {
		return record.Answer{Start: at(start), End: at(start + 1), How: record.HowGet, Name: "keep",
			Error: "context deadline exceeded"}
	}
	f := good(fired.Clean, "id1")
	f.add(4, failed(7.5))
	run := refused(t, f.write(t), "a get failed before the delete: context deadline exceeded")
	if text := run.String(); strings.Contains(text, "shows") {
		t.Errorf("nothing was shown:\n%s", text)
	}
	for _, variant := range []fired.Variant{fired.Twin, fired.Clean} {
		f = good(variant, "id1")
		f.add(len(f.observation.Lines)-1, failed(1285))
		run = refused(t, f.write(t), "a get failed at")
		if text := run.String(); strings.Contains(text, "wrong answer") {
			t.Errorf("a failed request is not a wrong answer:\n%s", text)
		}
	}
}

// One run copied under another ID is still one run.
func TestAgreeRefusesACopyWithAnotherID(t *testing.T) {
	t.Parallel()
	edit := func(i int, f *folder) {
		if i == 4 {
			f.editWrite(record.OpDelete, func(w *record.Write) { w.Start = at(39) + 4 })
		}
	}
	wantReason(t, Agree(nine(t, edit), ""), "deleted ghost in the same microsecond")
}

func TestAgreeKeepsNoRecords(t *testing.T) {
	t.Parallel()
	for _, run := range Agree(nine(t, nil), "").Runs {
		f := run.files
		if f.LogA.Lines != nil || f.LogB.Lines != nil || f.Observation.Lines != nil || f.Metrics.Lines != nil {
			t.Fatal("the lines of a judged run are still held")
		}
	}
}

func TestWhenItHealedIsPrinted(t *testing.T) {
	t.Parallel()
	text := Judge(good(fired.Break, "id1").write(t)).String()
	for _, want := range []string{"healed by the restart: all rounds are right from round ",
		" on, 20m36s after the confirmed delete", "20m36s  all rounds are right from round "} {
		if !strings.Contains(text, want) {
			t.Errorf("want %q in:\n%s", want, text)
		}
	}
}

// The saved run is judged in a copy that is gone afterwards. An error names the run folder.
func TestErrorAboutTheSavedRunNamesItsFolder(t *testing.T) {
	t.Parallel()
	dir := good(fired.Break, "id1").write(t)
	check(t, os.Remove(filepath.Join(dir, "a", "saved", "result.json")))
	reasons := strings.Join(refused(t, dir, "a/saved").Refusals, " ")
	if strings.Contains(reasons, "verdict-saved-") || !strings.Contains(reasons, filepath.Join(dir, "a", "saved")) {
		t.Errorf("got %q", reasons)
	}
}

func TestFieldTwiceInWant(t *testing.T) {
	t.Parallel()
	for _, want := range []string{`{"row":1,"variant":"twin","variant":"break","run":"id1"}`,
		`{"row":1,"variant":"break","run":"x","run":"id1"}`} {
		f := good(fired.Break, "id1")
		f.want = want
		refused(t, f.write(t), "twice")
	}
}

func TestCutOffZippedFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"b/apiserver-2.log", "a/saved/result.json"} {
		dir := good(fired.Break, "id1").write(t)
		path := filepath.Join(dir, name)
		zip(t, path)
		data, err := os.ReadFile(path + ".gz")
		check(t, err)
		check(t, os.WriteFile(path+".gz", data[:len(data)-4], 0o600))
		refused(t, dir, "unexpected EOF")
	}
}

// Without an observation the times of the logs are not looked at. A cut off log is still told.
func TestCutOffLogWithoutObservation(t *testing.T) {
	t.Parallel()
	// 4 bytes short of the end, and right after the gzip header of 10 bytes, where nothing can be unpacked.
	for _, keep := range []func(int) int{func(n int) int { return n - 4 }, func(int) int { return 10 }} {
		dir := good(fired.Break, "id1").write(t)
		check(t, os.Remove(filepath.Join(dir, "b", "observation.jsonl")))
		path := filepath.Join(dir, "b", "apiserver-2.log")
		zip(t, path)
		data, err := os.ReadFile(path + ".gz")
		check(t, err)
		check(t, os.WriteFile(path+".gz", data[:keep(len(data))], 0o600))
		refused(t, dir, "apiserver-2.log: unexpected EOF")
	}
}

// A change the watch was never told of is as wrong as one it was told of twice.
func TestWriteNeverShownBeforeTheDelete(t *testing.T) {
	t.Parallel()
	f := good(fired.Clean, "id1")
	// After the last round before the delete, so that no get or list can tell.
	f.add(4, write(record.OpUpdate, "keep", "14", 37, 38))
	refused(t, f.write(t), "already wrong before the delete: the watch never shows the update of keep at version 14")
}

// Only the delete of ghost on the first watch is its arrival there.
func TestArrivalIsTheDeleteOnTheFirstWatch(t *testing.T) {
	t.Parallel()
	for name, instead := range map[string]record.Watch{
		"the delete on the second watch": event(2, record.TypeDeleted, "ghost", "12", 42.2),
		"another change of ghost":        event(1, record.TypeModified, "ghost", "12", 42.2),
	} {
		f := good(fired.Twin, "id1")
		i := slices.IndexFunc(f.observation.Lines, func(l record.ObservationLine) bool {
			w, ok := l.(record.Watch)
			return ok && w.Type == record.TypeDeleted
		})
		f.observation.Lines[i] = instead
		deleted, _ := ghostDelete(f.observation)
		if err := listedWhileLate(f.observation, deleted); err == nil || !strings.Contains(err.Error(), "never arrived") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// The client writes an answer when it comes back, so the lines are not in the order asked.
func TestAnswersAreTakenInTheOrderTheyWereAsked(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	restart := slices.IndexFunc(f.observation.Lines, func(l record.ObservationLine) bool {
		_, ok := l.(record.Restart)
		return ok
	})
	// Written first of all after the restart, but asked last.
	f.add(restart+1, listAt(0, f.restartSecond+55, objects("13", "")))
	// Asked right after the delete, but written after all the rounds before the restart.
	f.add(restart, listAt(0, 40.01, objects("10", "11")))
	times := map[string]int64{}
	for _, m := range answerMoments(f.observation) {
		kind, _, _ := strings.Cut(m.what, ":")
		times[kind] = m.t
	}
	if times["first wrong answer"] != at(40.01) || times["last wrong answer"] <= at(40.01) {
		t.Errorf("wrong answers: %v", times)
	}
	if got := times["first right list after the restart"]; got != at(f.restartSecond+35.02) {
		t.Errorf("first right list at %d: %v", got, times)
	}
}
