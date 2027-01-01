package agree

// What agree asks of a twin in each row, and of the log of minus: that it is of this run.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// editAnswers changes every answer that matches.
func (f *folder) editAnswers(match func(record.Answer) bool, edit func(*record.Answer)) {
	for i, line := range f.observation.Lines {
		if a, ok := line.(record.Answer); ok && match(a) {
			edit(&a)
			f.observation.Lines[i] = a
		}
	}
}

func startsAt(s float64) func(record.Answer) bool {
	return func(a record.Answer) bool { return a.Start == at(s) }
}

func expiredPage(a record.Answer) bool { return a.Expired != nil && *a.Expired }

func endAt(s float64) func(*record.Answer) {
	return func(a *record.Answer) { a.End = at(s) }
}

// endsAt moves the end of the writes of ghost that begin at second from.
func (f *folder) endsAt(from, to float64) {
	for i, line := range f.observation.Lines {
		if w, ok := line.(record.Write); ok && w.Name == ghost && w.Start == at(from) {
			w.End = at(to)
			f.observation.Lines[i] = w
		}
	}
}

// twinCase is one edit of the good twin of a row. want is "" when it is still good.
type twinCase struct {
	name string
	row  int
	edit func(*folder)
	want string
}

func checkTwins(t *testing.T, cases []twinCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := goodRow(c.row, fired.Twin, "id1")
			c.edit(f)
			if c.want == "" {
				accepted(t, f)
			} else if run := refused(t, f.write(t), c.want); run.judged || len(run.Refusals) != 1 {
				t.Errorf("want one reason and no judging: %q", run.Refusals)
			}
		})
	}
}

// Rows 1 to 4: a list began while the change was late.
func TestTwinsThatListWhileTheChangeIsLate(t *testing.T) {
	t.Parallel()
	var cases []twinCase
	for row := 2; row <= 4; row++ {
		late := func(f *folder) {
			f.editAnswers(startsAt(40.01), func(a *record.Answer) { a.Start, a.End = at(43), at(43.1) })
		}
		cases = append(cases, twinCase{"row " + string(rune('0'+row)), row, late, "no list began between"})
	}
	checkTwins(t, cases)
}

// Rows 5, 6 and 9: the client's own request took as long as the hold.
func TestTwinsWhoseRequestWasLate(t *testing.T) {
	t.Parallel()
	get := func(s float64) func(*folder) {
		return func(f *folder) { f.editAnswers(startsAt(40.2), endAt(s)) }
	}
	ends := func(from, to float64) func(*folder) { return func(f *folder) { f.endsAt(from, to) } }
	checkTwins(t, []twinCase{
		{"row 5, the hold and no more", 5, ends(39, 41), ""},
		{"row 5, a slow update of 1.9 s", 5, ends(39, 40.9), "no update of ghost took 2s or more"},
		{"row 5, the other ends with the slow one", 5, ends(39.5, 41.5), ""},
		{"row 5, the other ends behind the slow one", 5, ends(39.5, 41.6), "no update of ghost took 2s or more"},
		{"row 6, the hold and no more", 6, func(*folder) {}, ""},
		{"row 6, a create of 1.9 s", 6, ends(39, 40.9), "the create of ghost took 1.9s"},
		{"row 9, the hold and no more", 9, func(*folder) {}, ""},
		{"row 9, a get of 1.9 s", 9, get(42.1), "the get of ghost right after the update took 1.9s"},
	})
}

// Row 5: the other update began inside the slow one.
func TestTwinOfRow5WhoseOtherUpdateBeganBefore(t *testing.T) {
	t.Parallel()
	f := goodRow(5, fired.Twin, "id1")
	twoUpdates := f.observation.Writes()[2:4]
	before, slow := twoUpdates[1], twoUpdates[0]
	before.Start, slow.Start = at(38.9), at(39)
	if err := slowUpdateAroundAnother(record.Observation{Lines: []record.ObservationLine{slow, before}},
		slow, 0); err == nil {
		t.Error("an update that began before the slow one is not inside it")
	}
}

// The edges of rows 5 and 9: a request that begins exactly on the bound counts.
func TestRequestsThatBeginOnTheBound(t *testing.T) {
	t.Parallel()
	slow := write(record.OpUpdate, "ghost", "12", 39, 41)
	other := write(record.OpUpdate, "ghost", "13", 39, 40)
	o := record.Observation{Lines: []record.ObservationLine{slow, other}}
	if err := slowUpdateAroundAnother(o, slow, 2*time.Second); err != nil {
		t.Errorf("an update that began with the slow one is inside it: %v", err)
	}
	get := func(name string, from, to float64) record.Answer {
		return record.Answer{Start: at(from), End: at(to), How: record.HowGet, Name: name, OK: true}
	}
	// The slow one may be either of the two in the file.
	o = record.Observation{Lines: []record.ObservationLine{other, slow}}
	if err := slowUpdateAroundAnother(o, slow, 2*time.Second); err != nil {
		t.Errorf("the slow update stands second: %v", err)
	}
	// Only the updates of ghost count: not its create, and not an update of keep.
	o.Lines = append(o.Lines, write(record.OpCreate, "ghost", "11", 3, 4), write(record.OpUpdate, "keep", "14", 51, 52))
	// Row 5 holds its log against the first update alone. minus saw the other one while that was out.
	if got := rowRules[5].requests(o, slow); !slices.Equal(got, []span{during(slow)}) {
		t.Errorf("row 5 looks at %v", got)
	}
	// The lines need not stand in the order asked. The first one asked from the end of the update on counts.
	for name, lines := range map[string][]record.ObservationLine{
		"asked as the update ends":  {get("ghost", 41, 43)},
		"written after a later one": {get("keep", 50, 50.1), get("ghost", 41.5, 43.5)},
	} {
		if err := slowGet(record.Observation{Lines: lines}, slow, 2*time.Second); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Row 9: a get that is not the next request is not the client's read after the update.
func TestTwinOfRow9WithoutItsGet(t *testing.T) {
	t.Parallel()
	o := rowObservation(9, fired.Twin, "id1")
	change := o.Writes()[2]
	o.Lines = slices.DeleteFunc(o.Lines, func(l record.ObservationLine) bool {
		a, ok := l.(record.Answer)
		return ok && a.Start == at(40.2)
	})
	err := slowGet(o, change, 0)
	if err == nil || err.Error() != "there is no get of ghost right after the update" {
		t.Errorf("got %v", err)
	}
	if err := slowGet(record.Observation{}, change, 0); err == nil {
		t.Error("nothing asked")
	}
}

// Row 8: so did every page two that was refused. Row 7: watch 1 got the create.
func TestTwinsOfRows7And8(t *testing.T) {
	t.Parallel()
	// Two more pages are refused, and held as long as the first.
	three := func(f *folder) {
		yes := true
		for _, s := range []float64{80.35, 105.35} {
			f.editAnswers(startsAt(s), func(a *record.Answer) {
				a.OK, a.Version, a.Objects, a.Expired, a.End = false, "", record.Objects{}, &yes, at(s+2)
			})
		}
	}
	noCreate := func(f *folder) {
		f.without(func(l record.ObservationLine) bool {
			w, ok := l.(record.Watch)
			return ok && w.Watch == 1 && w.Name == ghost
		})
	}
	checkTwins(t, []twinCase{
		{"three refused pages", 8, three, ""},
		{"one of three came back at once", 8, func(f *folder) {
			three(f)
			f.editAnswers(startsAt(80.35), endAt(80.5))
		}, "a refused page two took 150ms, want 2s or more"},
		{"a refused page of the hold and no more", 8, func(f *folder) { f.editAnswers(expiredPage, endAt(57.35)) }, ""},
		{"a refused page of 1.9 s", 8, func(f *folder) { f.editAnswers(expiredPage, endAt(57.25)) },
			"a refused page two took 1.9s"},
		{"no page two was refused", 8, func(f *folder) {
			f.editAnswers(expiredPage, func(a *record.Answer) {
				no := false
				a.OK, a.Version, a.Expired = true, "20", &no
				a.Objects = f.observation.Answers()[0].Objects
				for _, other := range f.observation.Answers() {
					if other.Page == 2 && other.Start == at(80.35) {
						a.Objects = other.Objects
					}
				}
			})
		}, "no page two was refused"},
		{"watch 1 never got the create", 7, noCreate, "the create of ghost never arrived on the watch"},
	})
}

// Each log of minus of run B is of this run: minus first saw what it tells of while the client's
// request for it was out.
func TestLogOfAnotherTime(t *testing.T) {
	t.Parallel()
	eachRow(t, func(t *testing.T, number int) {
		f := goodRow(number, fired.Twin, "id1")
		shiftLog(f, -5*time.Minute)
		// The clean-ups moved too, which this test is not about.
		reasons := Judge(f.write(t)).Refusals
		if !slices.ContainsFunc(reasons, func(r string) bool { return strings.Contains(r, "b/minus.jsonl: not of this") }) {
			t.Errorf("%q", reasons)
		}
	})
}

// Row 8: minus sees the refusal while a page two is out, with no time to spare.
func TestEdgesOfThePageOfARefusal(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		from, to float64
		of       bool
	}{
		"begins as minus sees it": {55.45, 55.5, true},
		"ends as minus sees it":   {55.35, 55.45, true},
		"begins just after":       {55.451, 55.5, false},
		"ends just before":        {55.35, 55.449, false},
		// The list of the round is then out when minus sees the refusal, which is not enough.
		"only a list is out": {55.46, 55.5, false},
	} {
		f := goodRow(8, fired.Clean, "id1")
		f.editAnswers(expiredPage, func(a *record.Answer) { a.Start, a.End = at(c.from), at(c.to) })
		if name == "only a list is out" {
			f.editAnswers(startsAt(55.2), endAt(55.455))
		}
		reasons := Judge(f.write(t)).Refusals
		if (len(reasons) == 0) != c.of {
			t.Errorf("%s: %q", name, reasons)
		}
	}
}

// Row 8 may have a page two refused before the change: an answer, not a failure.
func TestRefusedPageBeforeTheChange(t *testing.T) {
	t.Parallel()
	f := goodRow(8, fired.Clean, "id1")
	yes := true
	f.editAnswers(startsAt(30.35), func(a *record.Answer) {
		a.OK, a.Version, a.Objects, a.Expired = false, "", record.Objects{}, &yes
	})
	accepted(t, f)
}

// Row 8: what minus first saw is a refusal of a page, long after the update, and is called that.
func TestWhatRow8CallsTheFirstSight(t *testing.T) {
	t.Parallel()
	f := goodRow(8, fired.Clean, "id1")
	run := Judge(f.write(t))
	if text := run.String(); !strings.Contains(text, "first refusal seen by minus") ||
		strings.Contains(text, "first seen by minus") {
		t.Errorf("the timeline of row 8:\n%s", text)
	}
	f.editAnswers(expiredPage, func(a *record.Answer) { a.Start = at(55.46) })
	refused(t, f.write(t), "b/minus.jsonl: not of this run: no page two was out when etcd refused the read")
}

// Row 7: the create follows 5 updates of keep at once. The rule of every row stays: watch 1 has to
// show the last of them before the create begins, so the client of run B has to wait for it.
func TestFifthUpdateOfKeepInRow7(t *testing.T) {
	t.Parallel()
	f := goodRow(7, fired.Clean, "id1")
	var fifth record.Write
	updates := 0
	for _, w := range f.observation.Writes() {
		if w.Name == keep && w.Op == record.OpUpdate && w.Start < at(39) {
			fifth, updates = w, updates+1
		}
	}
	if updates != 5 {
		t.Fatalf("%d updates of keep before the create, want 5", updates)
	}
	for i, line := range f.observation.Lines {
		if w, ok := line.(record.Watch); ok && w.Watch == 1 && w.Version == fifth.Version {
			w.T = at(39.05)
			f.observation.Lines[i] = w
		}
	}
	refused(t, f.write(t), "already wrong before the create: the watch never shows the update of keep")
}

// Row 5: the other write is an update of ghost. An update of keep inside the slow one is not it.
func TestTwinOfRow5WantsAnotherUpdateOfGhost(t *testing.T) {
	t.Parallel()
	slow := write(record.OpUpdate, "ghost", "12", 39, 41)
	ofKeep := write(record.OpUpdate, "keep", "13", 39.5, 40)
	o := record.Observation{Lines: []record.ObservationLine{slow, ofKeep}}
	if err := slowUpdateAroundAnother(o, slow, 2*time.Second); err == nil {
		t.Error("an update of keep passed for the other update of ghost")
	}
}
