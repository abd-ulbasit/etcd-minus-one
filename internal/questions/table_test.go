package questions

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// An edit changes the good observation in one way.
type edit func(o *record.Observation)

// change edits every line of type L for which pick says true.
func change[L record.ObservationLine](pick func(L) bool, do func(*L)) edit {
	return func(o *record.Observation) {
		for i, line := range o.Lines {
			if l, ok := line.(L); ok && pick(l) {
				do(&l)
				o.Lines[i] = l
			}
		}
	}
}

func drop[L record.ObservationLine](pick func(L) bool) edit {
	return func(o *record.Observation) {
		o.Lines = slices.DeleteFunc(o.Lines, func(line record.ObservationLine) bool {
			l, ok := line.(L)
			return ok && pick(l)
		})
	}
}

// insert puts a line after the first line of type L for which pick says true.
func insert[L record.ObservationLine](pick func(L) bool, line record.ObservationLine) edit {
	return func(o *record.Observation) {
		for i, old := range o.Lines {
			if l, ok := old.(L); ok && pick(l) {
				o.Lines = slices.Insert(o.Lines, i+1, line)
				return
			}
		}
		panic("insert: no such line")
	}
}

// round is the round that began at this second.
func roundNumber(seconds float64) int {
	for _, a := range good().Answers() {
		if a.Start == at(seconds) && a.Round > 0 {
			return a.Round
		}
	}
	panic("no round at that second")
}

func in(seconds float64, how, name string) func(record.Answer) bool {
	n := roundNumber(seconds)
	return func(a record.Answer) bool { return a.Round == n && a.How == how && a.Name == name }
}

func shows(seconds float64, how, name string, objects record.Objects) edit {
	return change(in(seconds, how, name), func(a *record.Answer) { a.Objects = objects })
}

func roundsBetween(from, to float64) func(record.Answer) bool {
	return func(a record.Answer) bool { return a.Round > 0 && a.Start >= at(from) && a.Start < at(to) }
}

// lone is the list of round 0 that began at this second.
func lone(seconds float64) func(record.Answer) bool {
	return func(a record.Answer) bool { return a.Round == 0 && a.Start == at(seconds) }
}

func eventAt(seconds float64) func(record.Watch) bool {
	return func(w record.Watch) bool { return w.T == at(seconds) }
}

func writeAt(seconds float64) func(record.Write) bool {
	return func(w record.Write) bool { return w.Start == at(seconds) }
}

func theRestart(record.Restart) bool { return true }

// Every line of this table is run as written, and again in format 2.
func edited(e edit, v2 bool) record.Observation {
	o := good()
	e(&o)
	if v2 {
		o = inFormat2(o)
	}
	return o
}

// verdicts are the three answers in the order of the questions.
type verdicts [3]Verdict

func judged(r Report) verdicts {
	return verdicts{r.Confirmed.Verdict, r.Agreement.Verdict, r.InOrder.Verdict}
}

var (
	allYes = verdicts{Yes, Yes, Yes}
	cannot = verdicts{CannotJudge, CannotJudge, CannotJudge}
)

type row struct {
	name string
	edit edit
	want verdicts
}

func check(t *testing.T, rows []row) {
	for _, c := range rows {
		t.Run(c.name, func(t *testing.T) {
			for _, v2 := range []bool{false, true} {
				report := Judge(edited(c.edit, v2))
				if got := judged(report); got != c.want {
					t.Errorf("format 2 %v: got %v, want %v\n%+v", v2, got, c.want, report)
				}
				for _, r := range []Result{report.Confirmed, report.Agreement, report.InOrder} {
					if (r.Verdict == Yes) != (r.Reason == "") {
						t.Errorf("a yes has no reason and every other answer has one: %+v", r)
					}
				}
			}
		})
	}
}

func TestGood(t *testing.T) {
	report := Judge(good())
	if got := judged(report); got != allYes || report.Healed != (Healed{}) {
		t.Fatalf("got %+v", report)
	}
}

func TestWrongState(t *testing.T) {
	check(t, []row{
		{"deleted object still in the list", shows(80, record.HowList, "", before.list()), verdicts{No, No, Yes}},
		{"deleted object still in a get", shows(80, record.HowGet, "ghost", get("ghost", "11")), verdicts{No, No, Yes}},
		{"an object shown before it was created",
			insert(writeAt(1), answer(0, record.HowList, "", 2.5, before.list())), verdicts{No, Yes, Yes}},
		{"created object missing", shows(10, record.HowList, "", state{keep: "10"}.list()), verdicts{No, Yes, Yes}},
		{"old version after an update", shows(80, record.HowGet, "keep", get("keep", "10")), verdicts{No, No, Yes}},
		{"state of a write not yet begun", shows(10, record.HowGet, "keep", get("keep", "13")), verdicts{No, Yes, Yes}},
		{"state of a write not yet begun in an OPEN", change(eventAt(7), func(w *record.Watch) {
			w.Objects = state{keep: "13", ghost: "11"}.list()
		}), verdicts{No, No, Yes}},
	})
}

func TestOverlap(t *testing.T) {
	check(t, []row{
		{"write overlaps the answer, new state", change(lone(42.45), func(a *record.Answer) {
			a.Objects = after.list()
		}), allYes},
		{"write overlaps the answer, old state", change(lone(221), func(a *record.Answer) {
			a.Start, a.End, a.Objects = at(42.6), at(42.7), gone.list()
		}), allYes},
	})
}

func TestAgreement(t *testing.T) {
	// The list of the round overlaps nothing, so a change to it breaks question 1 too.
	check(t, []row{
		{"get and list differ", shows(80, record.HowList, "", state{}.list()), verdicts{No, No, Yes}},
		{"list and copy differ", change(eventAt(7), func(w *record.Watch) {
			w.Objects = state{ghost: "11"}.list()
		}), verdicts{No, No, Yes}},
		{"only the copy differs", insert(eventAt(42.9), event(1, record.TypeAdded, "ghost", "14", 150)), verdicts{Yes, No, No}},
		{"only a version differs", shows(80, record.HowList, "", state{keep: "14"}.list()), verdicts{No, No, Yes}},
		{"only one middle round differs", shows(133, record.HowList, "", before.list()), verdicts{No, No, Yes}},
		{"only a round after the restart differs", shows(250, record.HowList, "", before.list()), verdicts{No, No, Yes}},
		{"only the copy of the second watch differs",
			insert(eventAt(223), event(2, record.TypeAdded, "ghost", "14", 240)), verdicts{Yes, No, Yes}},
		{"the copy differs 29 seconds after the last write, and agrees later",
			change(eventAt(42.9), func(w *record.Watch) { w.T = at(72.5) }), allYes},
		{"the copy still differs 30 seconds after the last write",
			change(eventAt(42.9), func(w *record.Watch) { w.T = at(73.5) }), verdicts{Yes, No, Yes}},
		// The round begins 29.8 seconds after the last write and ends after the 30.
		{"a round that begins before the quiet time does not count", edits(drop(roundsBetween(73, 74)),
			shifted(72, 800_000), change(eventAt(42.9), func(w *record.Watch) { w.T = at(73.5) })), allYes},
	})
}

// createdAgain makes ghost once more after the update, and the watch shows it with this event.
func createdAgain(seen record.Watch) edit {
	later := func(how, name string) func(record.Answer) bool {
		return func(a record.Answer) bool { return a.Start >= at(43.6) && a.How == how && a.Name == name }
	}
	again := state{keep: "13", ghost: "15"}
	return edits(insert(writeAt(42.5), write(record.OpCreate, "ghost", "15", 43.4, 43.6)),
		insert(eventAt(42.9), seen),
		change(later(record.HowGet, "ghost"), func(a *record.Answer) { a.Objects = get("ghost", "15") }),
		change(later(record.HowList, ""), func(a *record.Answer) { a.Objects = again.list() }),
		change(eventAt(223), func(w *record.Watch) { w.Objects = again.list() }))
}

// A create returns a version, so both its type and its version are compared.
func TestOrderOfACreate(t *testing.T) {
	seen := func(typ, version string) edit { return createdAgain(event(1, typ, "ghost", version, 43.5)) }
	check(t, []row{
		{"the create is seen", seen(record.TypeAdded, "15"), allYes},
		{"wrong version of a create", seen(record.TypeAdded, "16"), verdicts{Yes, No, No}},
		{"wrong type of a create", seen(record.TypeModified, "15"), verdicts{Yes, Yes, No}},
	})
}

func TestOrder(t *testing.T) {
	deleted, updated := eventAt(41.5), eventAt(42.9)
	check(t, []row{
		{"change missing and a later one seen", drop(deleted), verdicts{Yes, No, No}},
		{"change seen twice", insert(updated, event(1, record.TypeModified, "keep", "13", 43)), verdicts{Yes, Yes, No}},
		{"changes swapped", func(o *record.Observation) {
			// The update comes first, after its write began.
			change(deleted, func(w *record.Watch) {
				w.T, w.Type, w.Name, w.Version = at(42.6), record.TypeModified, "keep", "13"
			})(o)
			change(updated, func(w *record.Watch) { w.Type, w.Name, w.Version = record.TypeDeleted, "ghost", "12" })(o)
		}, verdicts{Yes, Yes, No}},
		{"wrong object", change(deleted, func(w *record.Watch) { w.Name = "keep" }), verdicts{Yes, No, No}},
		{"wrong type", change(deleted, func(w *record.Watch) { w.Type = record.TypeModified }), verdicts{Yes, No, No}},
		{"wrong version", change(updated, func(w *record.Watch) { w.Version = "14" }), verdicts{Yes, No, No}},
		{"change missing and no later one seen", drop(updated), verdicts{Yes, CannotJudge, CannotJudge}},
		{"no change seen at all", drop(func(w record.Watch) bool { return w.Name == "keep" || w.Name == "ghost" }),
			verdicts{Yes, CannotJudge, CannotJudge}},
	})
}

// A stalled watch excuses only the difference it could have made.
func TestStalledAndWrong(t *testing.T) {
	stalled := drop(eventAt(42.9))
	check(t, []row{
		{"stalled, and get and list differ", func(o *record.Observation) {
			stalled(o)
			shows(80, record.HowList, "", before.list())(o)
		}, verdicts{No, No, CannotJudge}},
		{"stalled, and the copy was wrong before the missing write", func(o *record.Observation) {
			stalled(o)
			change(eventAt(7), func(w *record.Watch) { w.Objects = state{keep: "9", ghost: "11"}.list() })(o)
		}, verdicts{No, No, CannotJudge}},
		{"stalled, and the copy of the second watch is wrong",
			edits(stalled, insert(eventAt(223), event(2, record.TypeAdded, "ghost", "14", 240))),
			verdicts{Yes, No, CannotJudge}},
	})
}

// The list before the second watch is right, so only the OPEN itself can show the deleted ghost.
func TestTheOpenAfterTheRestart(t *testing.T) {
	o := good()
	change(eventAt(223), func(w *record.Watch) { w.Objects = state{keep: "13", ghost: "11"}.list() })(&o)
	report := Judge(o)
	if got, want := judged(report), (verdicts{No, No, Yes}); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
	if !strings.HasPrefix(report.Confirmed.Reason, "the OPEN of watch 2 shows ghost") {
		t.Errorf("%+v", report.Confirmed)
	}
}
