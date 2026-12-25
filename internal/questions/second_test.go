package questions

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The lines of the table about the second client, watch 3.

func TestSecondClient(t *testing.T) {
	third := func(w record.Watch) bool { return w.Watch == 3 }
	opened := func(t float64) edit {
		return change(func(w record.Watch) bool { return w.Watch == 3 && w.Type == record.TypeOpen },
			func(w *record.Watch) { w.T = at(t) })
	}
	checkRefused(t, []unjudged{
		{"no second client", 1, drop(third), `never opened`},
		{"it opened before the change", 1, opened(40), `before the last step`},
		{"it opened as the last step ended", 1, opened(42), `before the last step`},
		{"before the delete in row 2", 2, opened(41.45), `before the last step`},
		// Update A started first and ends last, at 43. B ended at 42.
		{"while the held update of row 5 is under way", 5, opened(42.5), `before the last step`},
		{"before the put-back in row 7", 7, opened(44), `before the last step`},
		{"after the update of keep", 1, opened(51.2), `too late`},
		{"as the update of keep starts", 1, opened(51), `too late`},
		{"it closed early", 1, change(func(w record.Watch) bool { return w.Watch == 3 && w.Type == record.TypeClosed },
			func(w *record.Watch) { w.T = at(100) }), `watch 3 closed early`},
		{"it never closed", 1, drop(func(w record.Watch) bool { return w.Watch == 3 && w.Type == record.TypeClosed }),
			`watch 3 had not closed`},
		{"no quiet round after it opened", 1, edits(opened(204),
			change(writeAt(51), func(w *record.Write) { w.Start, w.End = at(205), at(206) }),
			change(func(w record.Watch) bool { return w.T == at(51.5) },
				func(w *record.Watch) { w.T = at(206) })), `after watch 3 opened`},
		{"a change before its write began", 1, change(func(w record.Watch) bool { return w.Watch == 3 && w.T == at(51.5) },
			func(w *record.Watch) { w.T = at(50.9) }), `before that write began`},
		{"a watch that does not exist", 1, change(eventAt(51.5), func(w *record.Watch) { w.Watch = 4 }), `is not 1, 2 or 3`},
		{"a watch below 1", 1, change(eventAt(51.5), func(w *record.Watch) { w.Watch = 0 }), `is not 1, 2 or 3`},
	})
	checkRows(t, []line{
		{"a microsecond after the last step", 1, change(func(w record.Watch) bool { return w.Watch == 3 && w.Type == record.TypeOpen },
			func(w *record.Watch) { w.T = at(42) + 1 }), allYes},
	})
}

func TestSecondClientsCopy(t *testing.T) {
	third := func(t float64) func(record.Watch) bool {
		return func(w record.Watch) bool { return w.Watch == 3 && w.T == at(t) }
	}
	oneRound := edits(
		insert(third(51.5), event(3, record.TypeAdded, "keep", "99", 152)),
		insert(third(152), event(3, record.TypeAdded, "keep", "13", 154)))
	nothing := drop(third(51.5))
	staleOpen := change(third(50.5), func(w *record.Watch) {
		w.Objects = objectsAt(workload(1, nil), at(10))
	})
	checkRows(t, []line{
		{"the copy differs in one middle round", 1, oneRound, verdicts{Yes, No, Yes}},
		{"it got nothing after it opened, and its copy is old", 1, nothing, verdicts{Yes, CannotJudge, Yes}},
		// The deleted ghost is in its list, and the later update of keep did reach it.
		{"something newer reached it", 1, staleOpen, verdicts{No, No, Yes}},
		{"nothing newer reached it", 1, edits(staleOpen, nothing), verdicts{No, CannotJudge, Yes}},
		// Watch 1 missed the later update and may be late. That excuses nothing of watch 3.
		{"the first watch is late and the second client's copy is wrong", 1, edits(
			drop(func(w record.Watch) bool { return w.Watch == 1 && w.T == at(51.5) }),
			insert(third(51.5), event(3, record.TypeAdded, "ghost", "99", 60))), verdicts{Yes, No, CannotJudge}},
		{"its copy holds what was never there, and it may be late", 1,
			edits(nothing, insert(third(50.5), event(3, record.TypeAdded, "ghost", "99", 60))), verdicts{Yes, CannotJudge, Yes}},
	})
}

// A second client that got one of two later updates is late with the other.
func TestSecondClientStopsHalfway(t *testing.T) {
	o := play(1, write(record.OpUpdate, "keep", "", 60, 61))
	drop(func(w record.Watch) bool { return w.Watch == 3 && w.T == at(61) })(&o)
	report := judgeRow(t, 1, o)
	if got, want := judged(report), (verdicts{Yes, CannotJudge, Yes}); got != want || report.Healed != (Healed{}) {
		t.Errorf("got %v, want %v\n%+v", got, want, report)
	}
}

// Healing is about both copies: it is not healed while the second client's copy is wrong.
func TestHealedSeesTheSecondClient(t *testing.T) {
	o := play(1)
	edits(insert(func(w record.Watch) bool { return w.Watch == 3 && w.T == at(51.5) },
		event(3, record.TypeAdded, "keep", "99", 152)),
		insert(func(w record.Watch) bool { return w.Watch == 3 && w.T == at(152) },
			event(3, record.TypeAdded, "keep", "13", 154)))(&o)
	report := judgeRow(t, 1, o)
	if report.Healed.How != Alone || !strings.Contains(report.Agreement.Reason, "the second client's copy") {
		t.Errorf("%+v", report)
	}
}

// With two writes at once, get and list may each show a right version and still differ. That round
// is not healed.
func TestHealedSeesGetAndListDiffer(t *testing.T) {
	o := play(5)
	reshow(90.1, 90.15, "ghost", as("13", "w1", "w2", "w3"))(&o)
	if report := judgeRow(t, 5, o); report.Healed.How != Alone {
		t.Errorf("%+v", report)
	}
}
