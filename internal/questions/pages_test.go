package questions

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// In the good run of row 8 keep is created with w0, ghost with w1 and version 11. Page one, at 20.5,
// shows ghost. ghost is updated at 41 and keep at 51, which no page two may show.

func pageOne(do func(*record.Answer)) edit {
	return change(func(a record.Answer) bool { return a.Page == 1 }, do)
}

// pageTwos edits every page two asked in [from, to).
func pageTwos(from, to float64, do func(*record.Answer)) edit {
	return change(func(a record.Answer) bool { return a.Page == 2 && a.Start >= at(from) && a.Start < at(to) }, do)
}

func showing(objects ...record.Object) func(*record.Answer) {
	return func(a *record.Answer) { a.Objects = append(record.Objects{}, objects...) }
}

func thing(name, version string, m ...string) record.Object {
	return record.Object{Name: name, Version: version, Marks: append([]string{}, m...)}
}

var (
	oldKeep  = thing("keep", "10", "w0")
	oldGhost = thing("ghost", "11", "w1")
)

func expire(a *record.Answer) {
	gone := true
	a.OK, a.Expired, a.Objects, a.Version, a.Error = false, &gone, record.Objects{}, "", "too old"
}

type pageCase struct {
	name    string
	run     record.Observation
	edit    edit
	want    verdicts
	four    Verdict
	because string // part of the reason of question 4
}

func checkPaged(t *testing.T, lines []pageCase) {
	for _, c := range lines {
		t.Run(c.name, func(t *testing.T) {
			o := c.run
			o.Lines = slices.Clone(o.Lines)
			c.edit(&o)
			report := judgeRow(t, 8, o)
			if judged(report) != c.want || report.Pages == nil || report.Pages.Verdict != c.four {
				t.Fatalf("want %v and %v, got %+v %+v", c.want, c.four, report, report.Pages)
			}
			if !strings.Contains(report.Pages.Reason, c.because) {
				t.Errorf("want the reason %q, got %q", c.because, report.Pages.Reason)
			}
		})
	}
}

func TestPageTwo(t *testing.T) {
	no := func(name string, e edit, because string) pageCase {
		return pageCase{name, play(8), e, allYes, No, because}
	}
	yes := func(name string, e edit) pageCase { return pageCase{name, play(8), e, allYes, Yes, ""} }
	all := func(do func(*record.Answer)) edit { return pageTwos(0, 999, do) }
	checkPaged(t, []pageCase{
		yes("the rest as it was, in every round", unchanged),
		yes("expired in every round", all(expire)),
		yes("first right, then expired", pageTwos(100, 999, expire)),
		yes("an object that is not ours", all(showing(oldKeep, thing("other", "1")))),
		no("a newer version", all(showing(thing("keep", "13", "w0"))), "keep at version 13"),
		no("a newer mark", all(showing(thing("keep", "10", "w0", "w3"))), "[w0 w3]"),
		no("a mark is missing", all(showing(thing("keep", "10"))), "keep at version 10"),
		no("one is missing", all(showing()), "no keep"),
		no("one of page one again", all(showing(oldKeep, oldGhost)), "ghost at version 11"),
		no("another list version", all(func(a *record.Answer) { a.Version = "21" }), "version 21"),
		no("one wrong page in a middle round", pageTwos(60, 61, showing()), "no keep"),
	})
}

// Each of these is a good run in which keep has another past before page one. It was deleted and made
// again in one, so page two must not show the one that was deleted: it was not there.
func TestWhatWasThereAtPageOne(t *testing.T) {
	deleted := write(record.OpDelete, "keep", "", 5, 5.5)
	again := write(record.OpCreate, "keep", "", 5.6, 5.8)
	updated := write(record.OpUpdate, "keep", "", 5, 5.5)
	created, newer := play(8, deleted, again), play(8, updated)
	checkPaged(t, []pageCase{
		{"one that was not there: deleted and made again", created, pageTwos(60, 61, showing(oldKeep)), allYes, No,
			"keep at version 10"},
		{"created again: the old mark is gone", created, unchanged, allYes, Yes, ""},
		{"updated before page one: both marks", newer, unchanged, allYes, Yes, ""},
		{"updated before page one: the state before", newer, pageTwos(0, 999, showing(oldKeep)), allYes, No,
			"keep at version 10"},
	})
}

// The marks of a file are sorted as text, so w10 comes before w9.
func TestMarksAtPageOneAreSorted(t *testing.T) {
	writes := []record.Write{
		write(record.OpCreate, "keep", "1", 1, 2), write(record.OpUpdate, "keep", "2", 3, 4),
	}
	writes[0].Mark, writes[1].Mark = "w9", "w10"
	judge := &run{writes: writes, pageOne: answer(0, record.HowPage, "", 5, nil)}
	held, err := judge.heldAtPageOne()
	if err != nil || !slices.Equal(held["keep"].Marks, []string{"w10", "w9"}) {
		t.Errorf("%v %+v", err, held)
	}
}

// Page one is judged by question 1, for the objects it shows: not for keep, which it does not.
func TestPageOneInQuestionOne(t *testing.T) {
	no := verdicts{No, Yes, Yes}
	checkPaged(t, []pageCase{
		{"an old ghost", play(8), pageOne(showing(thing("ghost", "9", "w1"))), no, Yes, ""},
		{"ghost without its last mark", play(8), pageOne(showing(thing("ghost", "11"))), no, Yes, ""},
	})
}

func TestPagesThatCannotBeJudged(t *testing.T) {
	isOne := func(a record.Answer) bool { return a.Page == 1 }
	round := func(seconds float64) int { return int(seconds) - 7 } // rounds come every second from 8
	two := func(n int, from float64) record.Answer { return page(2, n, from, record.Objects{oldKeep}) }
	during := func(from float64) edit {
		return edits(pageOne(showing(oldKeep)), pageTwos(0, 999, showing()),
			pageOne(func(a *record.Answer) { a.Start, a.End = at(from), at(from+0.1) }))
	}
	line := func(name string, run record.Observation, e edit, because string) pageCase {
		return pageCase{name, run, e, cannot, CannotJudge, because}
	}
	checkPaged(t, []pageCase{
		line("no page one", play(8), drop(isOne), "0 of page one"),
		line("page one twice", play(8), insert(isOne, page(1, 0, 20.7, record.Objects{oldGhost})), "2 of page one"),
		line("page one shows nothing of ours", play(8),
			edits(pageOne(showing()), pageTwos(0, 999, showing(oldKeep, oldGhost))), "neither keep nor ghost"),
		line("page one shows all of ours", play(8),
			edits(pageOne(showing(oldKeep, oldGhost)), pageTwos(0, 999, showing())), "nothing to show"),
		line("keep was deleted before page one", play(8, write(record.OpDelete, "keep", "", 5, 5.5)), unchanged,
			"nothing to show"),
		line("page one expired", play(8), pageOne(expire), "neither keep nor ghost"),
		line("page one after the update", playPaged(8, 45.5), unchanged, "before the update"),
		line("page one ends as the update starts", playPaged(8, 40.5),
			pageOne(func(a *record.Answer) { a.End = at(41) }), "before the update"),
		line("a write during page one", playPaged(8, 3.5), during(3.5), "under way at page one"),
		line("a write that ends as page one starts", playPaged(8, 3.5), during(4), "under way at page one"),
		line("a write that starts as page one ends", playPaged(8, 3.5),
			edits(during(2.5), pageOne(func(a *record.Answer) { a.End = at(3) })), "under way at page one"),
		line("a round without page two", play(8),
			drop(func(a record.Answer) bool { return a.Page == 2 && a.Round == round(60) }), "0 of page two, not 1"),
		line("a round with page two twice", play(8),
			insert(func(a record.Answer) bool { return a.Page == 2 && a.Round == round(60) }, two(round(60), 60.5)), "2 of page two, not 1"),
		line("page two before page one", play(8),
			insert(in(10, record.HowList, ""), two(round(10), 10.5)), "1 of page two, not 0"),
		line("page two outside the rounds", play(8), insert(isOne, two(0, 20.7)), "outside the rounds"),
		line("page two failed and had not expired", play(8), pageTwos(60, 61, func(a *record.Answer) {
			expire(a)
			a.Expired = new(bool)
		}), "a page failed"),
	})
}

func TestARoundThatBeginsAsPageOneEnds(t *testing.T) {
	checkPaged(t, []pageCase{
		{"it has its page two", play(8), pageOne(func(a *record.Answer) { a.End = at(21) }), allYes, Yes, ""},
	})
}

// A page in a row without pages: the file is not what the row does.
func TestAPageInARowWithoutPages(t *testing.T) {
	for name, line := range map[string]record.Answer{
		"page one": page(1, 0, 20.5, record.Objects{oldGhost}),
		"page two": page(2, 0, 20.5, record.Objects{}),
	} {
		o := play(1)
		insert(lone(50.4), line)(&o)
		report := judgeRow(t, 1, o)
		if judged(report) != cannot || report.Pages != nil || !strings.Contains(report.Confirmed.Reason, "has no pages") {
			t.Errorf("%s: %+v", name, report)
		}
	}
}

// A wrong page two makes its round wrong, so healing sees it.
func TestHealedPages(t *testing.T) {
	wrong := func(from, to float64) Healed {
		o := play(8)
		pageTwos(from, to, showing())(&o)
		return judgeRow(t, 8, o).Healed
	}
	if got := wrong(60, 61); got != (Healed{How: Alone, Round: 54}) {
		t.Errorf("one round: %+v", got)
	}
	if got := wrong(60, 999); got != (Healed{How: Never}) {
		t.Errorf("to the end: %+v", got)
	}
}

// The rule of one page two, for package agree. It takes the writes in the order they started, although
// a file has them as they came back, and it says nothing where page two cannot be worked out.
func TestPageRule(t *testing.T) {
	marked := func(w record.Write, mark string) record.Write {
		w.Mark = mark
		return w
	}
	created := marked(write(record.OpCreate, "keep", "10", 1, 2), "w0")
	updated := marked(write(record.OpUpdate, "keep", "12", 3, 4), "w1")
	one := page(1, 0, 5, record.Objects{})
	right := page(2, 1, 6, record.Objects{thing("keep", "12", "w0", "w1")})
	wrong := page(2, 1, 6, record.Objects{oldKeep})
	says := func(a record.Answer, lines ...record.ObservationLine) string {
		return PageRule(record.Observation{Lines: lines})(a)
	}
	// Another object is under way at page one: it is not ours.
	other := write(record.OpCreate, "other", "13", 4.5, 5.5)
	for _, lines := range [][]record.ObservationLine{
		{one, created, updated}, // page one is the first answer
		{updated, created, other, page(2, 1, 4.6, record.Objects{}), one},
	} {
		if got := says(right, lines...); got != "" {
			t.Errorf("the rest as it was: %q", got)
		}
		if got := says(wrong, lines...); !strings.Contains(got, "keep at version 10") {
			t.Errorf("an old keep: %q", got)
		}
	}
	during := write(record.OpUpdate, "keep", "14", 4.5, 5.5)
	for name, lines := range map[string][]record.ObservationLine{
		"no page one":           {created, updated, wrong},
		"a write under way":     {created, updated, during, one},
		"only a list of page 0": {created, updated, answer(0, record.HowList, "", 5, nil)},
	} {
		if got := says(wrong, lines...); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}
