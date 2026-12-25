package agree

// Row 8 asks pages of a list. package fired lets only runs of row 1 through, so what agree does with a
// page is tried on the parts that come after it.

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// pageAt is a page of the list of version 20.
func pageAt(number int, t float64, found record.Objects) record.Answer {
	a := listAt(0, t, found)
	a.How, a.Page, a.Version, a.Expired = record.HowPage, number, "20", new(bool)
	return a
}

func expiredAt(t float64) record.Answer {
	a := pageAt(2, t, record.Objects{})
	gone := true
	a.OK, a.Version, a.Expired, a.Error = false, "", &gone, "too old"
	return a
}

// keepAt is keep as a page shows it, with the mark of its create.
func keepAt(version string) record.Objects {
	return record.Objects{{Name: keep, Version: version, Marks: []string{"w0"}}}
}

func marked(w record.Write, mark string) record.Write {
	w.Mark = mark
	return w
}

// pagedRun has page one, of ghost alone, at second 2.5 of the run, and then these lines. keep was
// created before page one, so every page two has to show it at version 10. ghost is updated at 40.
func pagedRun(lines ...record.ObservationLine) record.Observation {
	return observed(append([]record.ObservationLine{
		marked(write(record.OpCreate, "keep", "10", 1, 2), "w0"),
		marked(write(record.OpCreate, "ghost", "11", 3, 4), "w1"),
		pageAt(1, 5, record.Objects{{Name: ghost, Version: "11", Marks: []string{"w1"}}}),
		marked(write(record.OpUpdate, "ghost", "12", 39, 40), "w2"),
	}, lines...)...)
}

func TestPageTwoBeforeTheChange(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		page record.Answer
		want string
	}{
		"right":   {pageAt(2, 10, keepAt("10")), ""},
		"expired": {expiredAt(10), ""},
		"wrong":   {pageAt(2, 10, keepAt("999")), "already wrong before the update: page two at"},
		"failed": {record.Answer{Start: at(10), End: at(11), How: record.HowPage, Page: 2, Error: "timeout"},
			"a page failed before the update: timeout"},
		"after": {pageAt(2, 50, keepAt("999")), ""},
	} {
		o := pagedRun(c.page)
		change := o.Writes()[2]
		got := wrongBefore(o, change)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q", name, got)
		}
	}
	// Page one is asked once, so one that is refused is a failure like any other.
	gone := expiredAt(5)
	gone.Page = 1
	o := pagedRun(gone)
	if got := wrongBefore(o, o.Writes()[2]); !strings.Contains(got, "a page failed") {
		t.Errorf("page one expired: got %q", got)
	}
}

func TestPageTwoInTheTimeline(t *testing.T) {
	t.Parallel()
	got := answerMoments(pagedRun(pageAt(2, 50, keepAt("10")), expiredAt(55), pageAt(2, 60, keepAt("999")),
		expiredAt(65), pageAt(2, 70, record.Objects{})))
	var text []string
	for _, m := range got {
		text = append(text, m.what)
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{"first wrong answer: page two", "shows keep at version 999",
		"last wrong answer: page two", "shows no keep", "first page two refused as expired"} {
		if !strings.Contains(all, want) {
			t.Errorf("want %q in:\n%s", want, all)
		}
	}
	first := func(m moment) bool { return m == moment{at(55), "first page two refused as expired"} }
	if !slices.ContainsFunc(got, first) || strings.Count(all, "expired") != 1 {
		t.Errorf("only the first expired page two, at second 55: %v", got)
	}
}

// The questions are those of the row of the folder. JudgeRow refuses a file of format 1 for every
// row but row 1, and names the row.
func TestTheQuestionsAreThoseOfTheRow(t *testing.T) {
	t.Parallel()
	f := readFolder(good(fired.Twin, "id1").write(t))
	f.row = rows.All()[7]
	got := f.questions()
	if got.Pages == nil || !strings.Contains(got.Confirmed.Reason, "not for row 8") {
		t.Errorf("%+v", got)
	}
}

// The verdicts of Judge ask them that way too. Package fired lets only row 1 through today, so the
// row is changed after it was asked.
func TestTheVerdictsAskTheQuestionsOfTheRow(t *testing.T) {
	t.Parallel()
	f := readFolder(good(fired.Twin, "id1").write(t))
	f.didTheFlagWork()
	f.row = rows.All()[7]
	run := f.verdicts()
	if run.answers.Pages == nil || !strings.Contains(run.answers.Confirmed.Reason, "not for row 8") {
		t.Errorf("%+v, refused: %q", run.answers, run.Refusals)
	}
}

func TestABreakWantsTheCheckerNameOfItsRow(t *testing.T) {
	t.Parallel()
	f := readFolder(good(fired.Break, "id1").write(t))
	etcd := Judge(f.Dir).etcd // "Reliable", the name of row 1
	for row, refused := range map[int]bool{1: false, 2: true} {
		f.row = rows.All()[row-1]
		reasons := strings.Join(mustBe(f, etcd, Judge(f.Dir).answers), "\n")
		if got := strings.Contains(reasons, `a break wants "Ordered" from etcd's checker`); got != refused {
			t.Errorf("row %d: %q", row, reasons)
		}
	}
}
