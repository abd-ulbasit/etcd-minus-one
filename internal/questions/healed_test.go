package questions

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestHealed(t *testing.T) {
	stale := func(from, to float64) edit {
		return change(func(a record.Answer) bool { return roundsBetween(from, to)(a) && a.How == record.HowList },
			func(a *record.Answer) { a.Objects = before.list() })
	}
	for _, c := range []struct {
		name string
		edit edit
		want Healed
	}{
		{"nothing was wrong", func(*record.Observation) {}, Healed{}},
		{"alone", stale(44, 80), Healed{How: Alone, Round: roundNumber(80)}},
		{"by the restart", stale(44, 210), Healed{How: ByRestart, Round: roundNumber(224)}},
		{"never", stale(44, 999), Healed{How: Never}},
		{"alone, after the restart", stale(224, 230), Healed{How: Alone, Round: roundNumber(230)}},
		{"only the copy was wrong, never", drop(eventAt(41.5)), Healed{How: ByRestart, Round: roundNumber(224)}},
		{"nothing is said of a stalled watch", drop(eventAt(42.9)), Healed{}},
		{"nothing is said of a run with a hole", drop(theRestart), Healed{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := good()
			c.edit(&o)
			if got := Judge(o).Healed; got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestVerdictWords(t *testing.T) {
	for verdict, want := range map[Verdict]string{Yes: "yes", No: "no", CannotJudge: "cannot judge", Verdict(9): "cannot judge"} {
		if verdict.String() != want {
			t.Errorf("%d is %q, want %q", int(verdict), verdict.String(), want)
		}
	}
}
