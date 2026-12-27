package questions

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// line is one line of the table of issue 70: one edit of a good run of one row.
type line struct {
	name string
	row  int
	edit edit
	want verdicts
}

func judgeRow(t *testing.T, number int, o record.Observation) Report {
	return JudgeRow(o, rowNumber(t, number))
}

func rowNumber(t *testing.T, number int) rows.Row {
	row, err := rows.ByNumber(number)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func checkRows(t *testing.T, lines []line) {
	for _, c := range lines {
		t.Run(c.name, func(t *testing.T) {
			o := play(c.row)
			c.edit(&o)
			report := judgeRow(t, c.row, o)
			if got := judged(report); got != c.want {
				t.Errorf("got %v, want %v\n%+v", got, c.want, report)
			}
		})
	}
}

type unjudged struct {
	name    string
	row     int
	edit    edit
	because string
}

func checkRefused(t *testing.T, lines []unjudged) {
	for _, c := range lines {
		t.Run(c.name, func(t *testing.T) {
			o := play(c.row)
			c.edit(&o)
			report := judgeRow(t, c.row, o)
			if got := judged(report); got != cannot || !strings.Contains(report.Confirmed.Reason, c.because) {
				t.Errorf("want cannot judge because %q, got %+v", c.because, report)
			}
		})
	}
}

func unchanged(*record.Observation) {}

func TestEveryRowsGoodRun(t *testing.T) {
	for number := 1; number <= 9; number++ {
		report := judgeRow(t, number, play(number))
		if judged(report) != allYes || report.Healed != (Healed{}) {
			t.Errorf("row %d: %+v", number, report)
		}
		// Only row 8 has pages, and only it answers question 4.
		if asked := report.Pages != nil; asked != (number == 8) {
			t.Errorf("row %d: question 4 asked: %v", number, asked)
		} else if asked && report.Pages.Verdict != Yes {
			t.Errorf("row %d: %+v", number, report.Pages)
		}
	}
}

// reshow changes one object in the answers that began in [from, to).
func reshow(from, to float64, name string, do func(*record.Object)) edit {
	return change(func(a record.Answer) bool { return a.Start >= at(from) && a.Start < at(to) },
		func(a *record.Answer) {
			a.Objects = slices.Clone(a.Objects)
			for i := range a.Objects {
				if a.Objects[i].Name == name {
					do(&a.Objects[i])
				}
			}
		})
}

func marks(m ...string) func(*record.Object) {
	return func(o *record.Object) { o.Marks = append([]string{}, m...) }
}

func as(version string, m ...string) func(*record.Object) {
	return func(o *record.Object) { o.Version, o.Marks = version, m }
}

// In row 5 ghost is created with w1. Update A (w2, version 12) is under way from 41 to 43, update B
// (w3, version 13) from 41.5 to 42, so etcd holds A's version in the end.
func TestMarks(t *testing.T) {
	listed := func(m ...string) edit { return reshow(80.2, 80.25, "ghost", marks(m...)) }
	no := verdicts{No, Yes, Yes}
	checkRows(t, []line{
		{"the mark of the create is missing", 5, listed("w2", "w3"), no},
		{"the mark of the first update is missing", 5, listed("w1", "w3"), no},
		{"the mark of the last update is missing", 5, listed("w1", "w2"), no},
		{"a mark nobody wrote", 5, listed("w1", "w2", "w3", "w9"), no},
		{"the mark of another object", 5, listed("w0", "w1", "w2", "w3"), no},
		{"a mark is missing in the OPEN of the second client", 5,
			change(eventAt(50.5), func(w *record.Watch) {
				w.Objects = slices.Clone(w.Objects)
				i := slices.IndexFunc(w.Objects, func(o record.Object) bool { return o.Name == "ghost" })
				w.Objects[i].Marks = []string{"w1", "w2"}
			}), no},
		{"a mark before its write had begun", 5, reshow(39, 39.5, "ghost", marks("w1", "w2")), no},
		{"a mark whose write has begun", 5, reshow(41, 41.5, "ghost", marks("w1", "w2")), allYes},
		// B is confirmed at 42 and A is not yet, at 42.2.
		{"only B confirmed: its mark alone", 5, reshow(42.2, 42.25, "ghost", marks("w1", "w3")), allYes},
		{"only B confirmed: its mark missing", 5, reshow(42.2, 42.25, "ghost", marks("w1", "w2")), no},
	})
}

func TestOverlappingWrites(t *testing.T) {
	// B [41.5, 43] ends after A [41, 42]: the watch then shows A first, and etcd holds B's version.
	turned := func(o *record.Observation) {
		writes := o.Writes()
		a, b := writes[2], writes[3]
		a.End, b.End = at(42), at(43)
		p := play(5)
		p.Lines = slices.Clone(p.Lines)
		change(writeAt(41), func(w *record.Write) { *w = a })(&p)
		change(writeAt(41.5), func(w *record.Write) { *w = b })(&p)
		reshow(42, 999, "ghost", as("13", "w1", "w2", "w3"))(&p)
		reshow(42, 43, "ghost", as("12", "w1", "w2"))(&p)
		for _, n := range []int{2, 3} {
			change(func(w record.Watch) bool { return w.Watch == n && w.Type == record.TypeOpen },
				func(w *record.Watch) {
					w.Objects = objectsAt(p.Writes(), w.T)
				})(&p)
		}
		change(eventAt(42), func(w *record.Watch) { w.Version = "12" })(&p)
		change(eventAt(43), func(w *record.Watch) { w.Version = "13" })(&p)
		*o = p
	}
	bEvent, aEvent := eventAt(42), eventAt(43)
	swapped := func(o *record.Observation) {
		change(bEvent, func(w *record.Watch) { w.Version = "12" })(o)
		change(aEvent, func(w *record.Watch) { w.Version = "13" })(o)
	}
	later := func(a, b float64) edit { return reshow(a, b, "ghost", as("13", "w1", "w2", "w3")) }
	fileOrder := func(o *record.Observation) {
		i := slices.IndexFunc(o.Lines, func(l record.ObservationLine) bool {
			w, ok := l.(record.Write)
			return ok && w.Start == at(41)
		})
		o.Lines[i], o.Lines[i+1] = o.Lines[i+1], o.Lines[i]
	}
	checkRows(t, []line{
		{"either version once both are confirmed: the other", 5, later(44, 44.5), allYes},
		{"B ends last", 5, turned, allYes},
		{"the file has them in the other order", 5, fileOrder, allYes},
		// Both are right for question 1. In one quiet round they are not the same map.
		{"get and list pick different versions", 5, later(90.2, 90.25), verdicts{Yes, No, Yes}},
		{"the watch shows them in the other order", 5, swapped, verdicts{Yes, No, Yes}},
		{"the watch shows one twice", 5, insert(bEvent, event(1, record.TypeModified, "ghost", "13", 42)),
			verdicts{Yes, Yes, No}},
		{"one not at all, then a later change", 5,
			drop(func(w record.Watch) bool { return w.Watch == 1 && w.T == at(42) }), verdicts{Yes, Yes, No}},
		{"a version of before both", 5, reshow(90, 90.5, "ghost", as("11", "w1", "w2", "w3")), verdicts{No, No, Yes}},
	})
}

func TestOverlapWithoutItsStep(t *testing.T) {
	early := func(from, to float64) edit {
		return change(writeAt(from), func(w *record.Write) { w.Start = at(to) })
	}
	checkRefused(t, []unjudged{
		{"an update and a delete at once", 2, early(41.5, 41.3), `before the write before it ended`},
		{"keep written while ghost is", 1, early(51, 1.5), `not updated after the last step`},
		{"keep created while ghost is", 1, early(3, 1.5), `before the write before it ended`},
		{"a third write at once, in the row with two", 5, insert(writeAt(41.5),
			record.Write{Start: at(42.5), End: at(42.8), Op: record.OpUpdate, Name: "keep", OK: true, Version: "40", Mark: "w40"}),
			`before the write before it ended`},
		// B ends first: what starts after B but before A ended overlaps A.
		{"a write inside the longer of the two", 5, insert(writeAt(41.5),
			record.Write{Start: at(42.2), End: at(44), Op: record.OpUpdate, Name: "ghost", OK: true, Version: "40", Mark: "w40"}),
			`before the write before it ended`},
	})
}

func TestStepsOnTheLimit(t *testing.T) {
	checkRows(t, []line{
		{"row 9: the get is asked as the update ends", 9,
			change(lone(42.2), func(a *record.Answer) { a.Start = at(42) }), allYes},
	})
	// It is the next update of keep, so the second client opened too late for it.
	o := play(1, write(record.OpUpdate, "keep", "", 60, 61))
	change(writeAt(51), func(w *record.Write) { w.Start = at(42) })(&o)
	if report := judgeRow(t, 1, o); !strings.Contains(report.Confirmed.Reason, "too late") {
		t.Errorf("%+v", report)
	}
}

func TestSteps(t *testing.T) {
	noPair := drop(writeAt(41.5))
	checkRefused(t, []unjudged{
		{"one of the two updates", 5, noPair, `ghost was never updated`},
		{"no update in row 2", 2, drop(writeAt(41)), `ghost was never updated`},
		{"no delete in row 2", 2, drop(writeAt(41.5)), `ghost was never deleted`},
		{"no create in row 3", 3, drop(writeAt(41)), `not both created`},
		{"row 9 without its get", 9, drop(lone(42.2)), `no get of ghost right after`},
		{"row 9: a round between the update and the get", 9,
			change(lone(42.2), func(a *record.Answer) { a.Start, a.End = at(43.5), at(43.6) }), `no get of ghost right after`},
		{"row 9: the next request is a get of keep", 9, change(lone(42.2), func(a *record.Answer) {
			a.Name, a.Objects = "keep", only(a.Objects, "keep")
		}), `no get of ghost right after`},
		{"row 9: the next get of ghost is one of a round", 9,
			change(lone(42.2), func(a *record.Answer) { a.Round = 35 }), `no get of ghost right after`},
		{"row 9: nothing is asked after the update", 9,
			drop(func(a record.Answer) bool { return a.Start >= at(42) }), `no get of ghost right after`},
		{"row 9: the get is asked before the update ended", 9,
			change(lone(42.2), func(a *record.Answer) { a.Start = at(41.9) }), `no get of ghost right after`},
		{"row 9: the second client opens during the get", 9,
			change(lone(42.2), func(a *record.Answer) { a.End = at(50.6) }), `before the last step`},
	})
}

// The row's change is the first change of ghost: another one before a step is not passed over. Row 2
// updates ghost before the delete, which row 1 does not.
func TestAnotherWriteBeforeTheStep(t *testing.T) {
	report := JudgeRow(play(2), rows.All()[0])
	if judged(report) != cannot || !strings.Contains(report.Confirmed.Reason, "updated at") {
		t.Errorf("%+v", report)
	}
}

// A step that nothing here looks for must not pass as done.
func TestUnknownStep(t *testing.T) {
	row := rows.Row{Number: 1, Steps: []rows.Step{rows.Delete, "dance"}}
	if report := JudgeRow(play(1), row); judged(report) != cannot || !strings.Contains(report.Confirmed.Reason, `"dance"`) {
		t.Errorf("%+v", report)
	}
}

func TestHoles(t *testing.T) {
	gets := func(a record.Answer) bool { return a.Start == at(80) }
	checkRefused(t, []unjudged{
		{"a write without a mark", 1, change(writeAt(1), func(w *record.Write) { w.Mark = "" }), `has no mark`},
		{"a mark used twice", 5, change(writeAt(41), func(w *record.Write) { w.Mark = "w1" }), `have the mark w1`},
		{"an answer without marks", 1, change(gets, func(a *record.Answer) {
			a.Objects = record.Objects{{Name: "keep", Version: "10"}}
		}), `without its marks`},
		{"an OPEN without marks", 1, change(eventAt(50.5), func(w *record.Watch) {
			w.Objects = record.Objects{{Name: "keep", Version: "10"}}
		}), `the OPEN of watch 3`},
	})
}

// The reader refuses a file that does not name format 2. A run made by hand is refused too, also in
// row 1.
func TestARunOfAnotherFormatIsNotJudged(t *testing.T) {
	for _, number := range []int{1, 2} {
		for _, format := range []int{0, 1, 3} {
			o := play(number)
			o.Run.Format = format
			report := judgeRow(t, number, o)
			want := "the run is of format " + strconv.Itoa(format) + ", not 2"
			if judged(report) != cannot || report.Confirmed.Reason != want {
				t.Errorf("row %d, format %d: %+v", number, format, report)
			}
		}
	}
}

// An answer that overlaps the delete and the new create may show the old object or the new one. The
// old one must still have its own marks.
func TestMarksOfTheOldObjectBesideANewCreate(t *testing.T) {
	writes := []record.Write{
		write(record.OpCreate, "ghost", "11", 1, 2), write(record.OpUpdate, "ghost", "12", 3, 4),
		write(record.OpDelete, "ghost", "", 41, 42), write(record.OpCreate, "ghost", "15", 43.4, 43.6),
	}
	writes[0].Mark, writes[1].Mark, writes[3].Mark = "w1", "w2", "w3"
	for name, c := range map[string]struct {
		version string
		marks   []string
		ok      bool
	}{
		"old, with its marks":            {"12", []string{"w1", "w2"}, true},
		"old, without its marks":         {"12", []string{}, false},
		"old, without the create's mark": {"12", []string{"w2"}, false},
		"new, with its mark":             {"15", []string{"w3"}, true},
		"new, without its mark":          {"15", []string{}, true}, // the create is not confirmed yet
	} {
		object := record.Object{Name: "ghost", Version: c.version, Marks: c.marks}
		shows := Wrong(writes, record.Answer{Start: at(41.95), End: at(43.5), How: record.HowList, Objects: record.Objects{object}})
		if (shows == "") != c.ok {
			t.Errorf("%s: %q", name, shows)
		}
	}
}

// In row 1 ghost is created again after it was deleted. The mark of the old one must be gone.
func TestMarkFromBeforeADelete(t *testing.T) {
	o := edited(createdAgain(event(1, record.TypeAdded, "ghost", "15", 43.5)))
	if report := Judge(o); judged(report) != allYes {
		t.Fatalf("%+v", report)
	}
	old := o.Writes()[1].Mark
	reshow(80, 80.5, "ghost", func(object *record.Object) {
		object.Marks = append([]string{old}, object.Marks...)
	})(&o)
	report := Judge(o)
	if got, want := judged(report), (verdicts{No, Yes, Yes}); got != want {
		t.Errorf("got %v, want %v\n%+v", got, want, report)
	}
}
