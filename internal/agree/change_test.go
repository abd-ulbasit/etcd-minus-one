package agree

// The change of a row may be a create, an update or a delete. These tests try each on the parts of
// agree that come after package fired.

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/runfolder"
)

// rowOf is a row with such a change: row 3 creates ghost, row 9 updates it, row 1 deletes it.
var rowOf = map[string]int{record.OpCreate: 3, record.OpUpdate: 9, record.OpDelete: 1}

var arrivesAs = map[string]string{
	record.OpCreate: record.TypeAdded, record.OpUpdate: record.TypeModified, record.OpDelete: record.TypeDeleted,
}

// changed makes the good run of the variant into one in which the change is op. For a create, nothing
// before it shows ghost.
func (f *folder) changed(op string) {
	version := map[string]string{record.OpCreate: "12", record.OpUpdate: "12"}[op]
	f.editWrite(record.OpDelete, func(w *record.Write) {
		w.Op, w.Version = op, version
		if version != "" {
			w.Mark = "w" + version
		}
	})
	for i, line := range f.observation.Lines {
		switch l := line.(type) {
		case record.Watch:
			if l.Name == ghost {
				l.Type, l.Version = arrivesAs[op], "12"
			}
			if op == record.OpCreate && l.T < at(39) && l.Objects != nil {
				l.Objects = objects("10", "")
			}
			f.observation.Lines[i] = l
		case record.Answer:
			if op == record.OpCreate && l.Start < at(39) && len(l.Objects) > 0 {
				l.Objects = slices.DeleteFunc(slices.Clone(l.Objects), func(o record.Object) bool { return o.Name == ghost })
				f.observation.Lines[i] = l
			}
		}
	}
	if op == record.OpCreate {
		f.without(func(l record.ObservationLine) bool {
			w, ok := l.(record.Write)
			return ok && w.Name == ghost && w.Version == "11"
		})
	}
}

// filesOf reads a folder of the variant and judges its run B as one of this row. minus saw the
// change as it was confirmed.
func filesOf(t *testing.T, row int, f *folder) *files {
	t.Helper()
	read := readFolder(f.write(t))
	number, err := rows.ByNumber(row)
	check(t, err)
	read.row = number
	read.flagB = &fired.Report{FirstSeen: at(40)}
	read.checkRunB()
	return read
}

// readAfter gives the twin of row 9 what it has to have: a get of ghost right after the update that
// took as long as the hold.
func (f *folder) readAfter() {
	for i, line := range f.observation.Lines {
		if a, ok := line.(record.Answer); ok && a.Start == at(40.01) {
			a.How, a.Name, a.End, a.Objects = record.HowGet, ghost, at(42.1), record.Objects{}
			f.observation.Lines[i] = a
		}
	}
}

func TestEveryKindOfChange(t *testing.T) {
	t.Parallel()
	for op, row := range rowOf {
		for _, variant := range variants {
			f := good(variant, "id1")
			f.changed(op)
			if op == record.OpUpdate && variant == fired.Twin {
				f.readAfter()
			}
			read := filesOf(t, row, f)
			if len(read.Problems) > 0 || read.change.Op != op || read.change.End != at(40) {
				t.Fatalf("%s, %s: %+v, %q", op, variant, read.change, read.Problems)
			}
			run := Run{Dir: read.Dir, files: read, judged: true,
				answers:  questions.Report{Healed: questions.Healed{How: questions.ByRestart, Round: 1}},
				timeline: timeline(read, *read.flagB, questions.Healed{})}
			text := run.String()
			for _, want := range []string{"timeline, from the confirmed " + op + ":", "  " + op + " confirmed",
				"after the confirmed " + op} {
				if !strings.Contains(text, want) {
					t.Errorf("%s, %s: want %q in:\n%s", op, variant, want, text)
				}
			}
			// The window starts with the change: the signals of a good break are all in it.
			signals, err := signalsOf(run)
			check(t, err)
			if (variant == fired.Break) != (len(signals) > 1) {
				t.Errorf("%s, %s: signals %v", op, variant, signals)
			}
			var a Agreement
			a.checkLength(run) // the run is long enough, but there are no clean-ups in this report
			if len(a.Refusals) != 1 || !strings.Contains(a.Refusals[0], "between the "+op+" and the restart") {
				t.Errorf("%s, %s: %q", op, variant, a.Refusals)
			}
		}
	}
}

func TestRefusalsNameTheChange(t *testing.T) {
	t.Parallel()
	for op, row := range rowOf {
		cases := map[string]func(f *folder){
			"failed before the " + op: func(f *folder) {
				f.add(4, record.Answer{Start: at(9), End: at(10), How: record.HowGet, Name: keep, Error: "timeout"})
			},
			"already wrong before the " + op + ": a list": func(f *folder) { f.add(4, listAt(0, 9, objects("9", ""))) },
			"already wrong before the " + op + ": the watch": func(f *folder) {
				f.add(4, event(1, record.TypeModified, keep, "99", 7.5))
			},
			"the " + op + " of ghost never arrived": func(f *folder) {
				f.without(func(l record.ObservationLine) bool {
					w, ok := l.(record.Watch)
					return ok && w.Name == ghost
				})
			},
			"between the confirmed " + op + " and its arrival": func(f *folder) {
				f.without(func(l record.ObservationLine) bool {
					a, ok := l.(record.Answer)
					return ok && (a.Start == at(40.01) || a.Start == at(40.6))
				})
			},
		}
		// Row 9 has no rule about lists: its twin is about its get, which twins_test.go tries.
		if op == record.OpUpdate {
			delete(cases, "the update of ghost never arrived")
			delete(cases, "between the confirmed update and its arrival")
		}
		for want, edit := range cases {
			f := good(fired.Twin, "id1")
			f.changed(op)
			if op == record.OpUpdate {
				f.readAfter()
			}
			edit(f)
			read := filesOf(t, row, f)
			if len(read.Problems) != 1 || !strings.Contains(read.Problems[0], want) {
				t.Errorf("want %q, got %q", want, read.Problems)
			}
		}
	}
}

func outage(what string, from float64) record.Outage {
	return record.Outage{What: what, Start: at(from), Ready: at(from + 0.1)}
}

// Row 7: the copy is made before the create of ghost, and put back after it.
func TestOutagesOfRow7(t *testing.T) {
	t.Parallel()
	made, old, now := outage(record.WhatCopy, 2.5), outage(record.WhatPutBackOld, 43), outage(record.WhatPutBackNow, 43)
	cases := []struct {
		name    string
		variant fired.Variant
		outages []record.Outage
		refused bool
	}{
		{"a break", fired.Break, []record.Outage{made, old}, false},
		{"a twin", fired.Twin, []record.Outage{made, now}, false},
		{"a clean run", fired.Clean, nil, false},
		{"an outage in a clean run", fired.Clean, []record.Outage{made}, true},
		{"a twin with one too few", fired.Twin, []record.Outage{made}, true},
		{"a twin with the outages of a break", fired.Twin, []record.Outage{made, old}, true},
		{"a break with the outages of a twin", fired.Break, []record.Outage{made, now}, true},
		{"a break without any", fired.Break, nil, true},
	}
	for _, c := range cases {
		f := good(c.variant, "id1")
		f.changed(record.OpCreate)
		// Nothing is late in row 7, so its twin needs no list while the create is on its way.
		f.without(func(l record.ObservationLine) bool {
			a, ok := l.(record.Answer)
			return ok && (a.Start == at(40.01) || a.Start == at(40.6))
		})
		read := readFolder(f.write(t))
		read.row = rows.All()[6]
		for _, o := range c.outages {
			read.Observation.Lines = append(read.Observation.Lines, o)
		}
		read.checkRunB()
		if refused := len(read.Problems) > 0; refused != c.refused ||
			(refused && !strings.Contains(read.Problems[0], "stops etcd like this")) {
			t.Errorf("%s: %q", c.name, read.Problems)
		}
	}
}

// A row with pages has a fourth answer, which counts like the others.
func TestTheAnswerAboutPagesCounts(t *testing.T) {
	t.Parallel()
	yes, no := questions.Result{Verdict: questions.Yes}, questions.Result{Verdict: questions.No, Reason: "a page"}
	report := questions.Report{Confirmed: yes, Agreement: yes, InOrder: yes, Pages: &no}
	f := readFolder(good(fired.Twin, "id1").write(t))
	f.row = rows.All()[7]
	etcd := Judge(f.Dir).etcd
	got, _ := mustBe(f, etcd, report)
	if len(got) != 1 || got[0] != "a twin wants four times yes: question 4 is no: a page" {
		t.Errorf("twin: %q", got)
	}
	run := Run{files: f, judged: true, answers: report}
	if text := run.String(); !strings.Contains(text, "question 4: no: a page") {
		t.Error(text)
	}
	if got := outcomeOf(run); !strings.Contains(got, "answers yes/yes/yes/no,") {
		t.Error(got)
	}
	f.Variant = fired.Break
	reasons, _ := mustBe(f, etcd, report)
	for _, reason := range reasons {
		if strings.Contains(reason, "question") {
			t.Errorf("a break whose only no is about pages: %q", reason)
		}
	}
}

func TestSignalsAreThoseOfTheWindowAndOfTheBreaksAlone(t *testing.T) {
	t.Parallel()
	a := Agree(nine(t, func(i int, f *folder) {
		if variants[i/runsPerVariant] == fired.Break {
			// Just before the delete is asked for.
			early, during := klogAt(38.9, "too early"), klogAt(39.5, "while asked for")
			f.log1 = strings.Replace(early, "I", "E", 1) + strings.Replace(during, "I", "E", 1) + f.log1
		}
		if variants[i/runsPerVariant] != fired.Clean {
			f.metrics.Lines = append(f.metrics.Lines,
				record.Metric{T: f.metrics.Lines[len(f.metrics.Lines)-1].T, Name: "both_total", Value: "1"})
		}
	}), "")
	text := a.String()
	if len(a.Refusals) > 0 || !strings.Contains(text, "between the delete and the restart") {
		t.Fatalf("%q\n%s", a.Refusals, text)
	}
	// The window starts when the change is asked for, not when it is confirmed.
	if !strings.Contains(text, "while asked for: noticed") {
		t.Errorf("a line between the delete and its answer is not listed:\n%s", text)
	}
	for _, not := range []string{"too early", "both_total"} {
		if strings.Contains(text, not) {
			t.Errorf("%q is listed:\n%s", not, text)
		}
	}
}

func TestTheNoteNamesTheChangeOfTheRuns(t *testing.T) {
	t.Parallel()
	var a Agreement
	for _, variant := range variants {
		for range runsPerVariant {
			a.Runs = append(a.Runs, Run{judged: true, files: &files{
				Folder: &runfolder.Folder{Variant: variant}, change: record.Write{Op: record.OpCreate}}})
		}
	}
	a.whoNoticed("")
	if len(a.Noticed) == 0 || !strings.Contains(a.Noticed[0], "between the create and the restart") {
		t.Errorf("%q, %q", a.Refusals, a.Noticed)
	}
}

// Without a run ID, a row or a variant there is nothing to look for in run B, and the reason is
// already told. An observation without lines would else give reasons made of nothing.
func TestRunBIsNotCheckedWithoutItsNames(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		id      string
		row     rows.Row
		variant fired.Variant
		checked bool
	}{
		"all there":  {"id1", rows.All()[0], fired.Break, true},
		"no run ID":  {"", rows.All()[0], fired.Break, false},
		"no row":     {"id1", rows.Row{}, fired.Break, false},
		"no variant": {"id1", rows.All()[0], "", false},
	} {
		f := &files{Folder: &runfolder.Folder{Variant: c.variant}, row: c.row}
		f.Observation.Run.ID = c.id
		f.checkRunB()
		if checked := len(f.Problems) > 0; checked != c.checked {
			t.Errorf("%s: %q", name, f.Problems)
		}
	}
}
