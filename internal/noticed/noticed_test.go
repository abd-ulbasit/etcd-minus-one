package noticed

import (
	"reflect"
	"strings"
	"testing"
)

var (
	grown = Signal{Kind: Metric, Name: "checks_total", Labels: `status="failure"`}
	line  = Signal{Kind: LogLine, Name: `E checker.go:# "failed"`}
)

// sets makes n runs, of which the first "with" raised the signal.
func sets(n, with int, signal Signal) []Set {
	runs := make([]Set, n)
	for i := range runs {
		runs[i] = Set{}
		if i < with {
			runs[i][signal] = true
		}
	}
	return runs
}

func TestCompare(t *testing.T) {
	cases := []struct {
		name                 string
		breaks, twins, clean int
		want                 string // "" when the signal is not listed
	}{
		{"only in breaks", 3, 0, 0, "noticed: 3 of 3 breaks, 0 of 6 other runs"},
		{"in 2 of 3", 2, 0, 0, "2 of 3 breaks, 0 of 6 other runs"},
		{"in one twin", 3, 1, 0, "3 of 3 breaks, 1 of 6 other runs"},
		{"in one clean run", 3, 0, 1, "3 of 3 breaks, 1 of 6 other runs"},
		{"just more frequent", 3, 2, 2, "3 of 3 breaks, 4 of 6 other runs"},
		{"in every twin and no clean run", 3, 3, 0, ""},
		{"in every clean run and no twin", 3, 0, 3, ""},
		{"everywhere", 3, 3, 3, ""},
		{"as frequent as in twins", 2, 2, 0, ""},
		{"as frequent as in clean runs", 2, 0, 2, ""},
		{"less frequent", 1, 2, 2, ""},
		{"only elsewhere", 0, 1, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows, err := Compare(sets(3, c.breaks, grown), sets(3, c.twins, grown), sets(3, c.clean, grown))
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" {
				if len(rows) != 0 {
					t.Fatalf("listed: %v", rows)
				}
				return
			}
			want := `metric checks_total{status="failure"}: ` + c.want
			if len(rows) != 1 || rows[0].String() != want {
				t.Fatalf("got %v, want %s", rows, want)
			}
			if rows[0].Noticed() != strings.HasPrefix(c.want, "noticed") {
				t.Fatalf("Noticed() is %v", rows[0].Noticed())
			}
		})
	}
}

func TestCompareOrder(t *testing.T) {
	a := Signal{Kind: Metric, Name: "a_total", Labels: `x="1"`}
	b := Signal{Kind: Metric, Name: "a_total", Labels: `x="2"`}
	c := Signal{Kind: Metric, Name: "b_total"}
	all := Set{a: true, b: true, c: true, line: true, grown: true}
	for range 20 { // map order is random
		rows, err := Compare([]Set{all, all, all}, sets(3, 0, a), sets(3, 0, a))
		if err != nil {
			t.Fatal(err)
		}
		var got []Signal
		for _, row := range rows {
			got = append(got, row.Signal)
		}
		want := []Signal{line, a, b, c, grown}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestCompareWantsThreeOfEach(t *testing.T) {
	for _, n := range [][3]int{{2, 3, 3}, {4, 3, 3}, {3, 2, 3}, {3, 4, 3}, {3, 3, 2}, {3, 3, 4}, {0, 0, 0}} {
		if _, err := Compare(sets(n[0], 0, grown), sets(n[1], 0, grown), sets(n[2], 0, grown)); err == nil {
			t.Errorf("%d breaks, %d twins and %d clean runs were accepted", n[0], n[1], n[2])
		}
	}
}

func TestNoteSaysWhatWasNotLookedAt(t *testing.T) {
	for _, limit := range []string{"between the create and the restart", "Gauges", "_total or _count",
		"after the last reading", "recording rule"} {
		if !strings.Contains(Note("create"), limit) {
			t.Errorf("the note does not speak of %q: %s", limit, Note("create"))
		}
	}
}

// A metric without labels has no braces.
func TestRowWithoutLabels(t *testing.T) {
	row := Row{Signal: Signal{Kind: Metric, Name: "a_total"}, Breaks: 1}
	if got, want := row.String(), "metric a_total: 1 of 3 breaks, 0 of 6 other runs"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
