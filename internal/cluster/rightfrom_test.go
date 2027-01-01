package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
)

func TestRightFrom(t *testing.T) {
	lose := func(m *made, second float64) {
		editGet(&m.roundAt(second).Gets[0], gone)
	}
	cases := []struct {
		name  string
		wrong []float64
		want  int64
	}{
		{"none wrong", nil, at(462)},
		{"two rounds", []float64{472, 502}, at(507)},
		{"the last round but one", []float64{792}, at(797)},
		{"the last round", []float64{797}, 0},
	}
	for _, c := range cases {
		m := build(t, row1())
		for _, second := range c.wrong {
			lose(m, second)
		}
		got := m.judge().Steps[1]
		if got.RightFrom != c.want {
			t.Errorf("%s: right from %d, want %d", c.name, got.RightFrom, c.want)
		}
	}
	// An answer that cannot be judged is not right either.
	m := build(t, row1())
	m.tamper(t, 1, oneGet, sets, "web", showAs("web", 5, "w1", "w2"))
	if got := m.judge().Steps[1]; got.RightFrom != at(707) || got.Confirmed.Verdict != C {
		t.Errorf("after one that cannot be judged: %+v", got)
	}
}

// A "no" that was seen stays one, whatever else could not be judged, and the first reason of the
// worst answer is told.
func TestWorse(t *testing.T) {
	results := []questions.Result{yes(), cannot("first cannot"), cannot("second cannot"), no("first no"), no("second no")}
	order := func(picked ...int) string {
		result := yes()
		for _, i := range picked {
			result = worse(result, results[i])
		}
		return result.Reason
	}
	cases := map[string][]int{
		"":             {0, 0},
		"first cannot": {0, 1, 0, 2},
		"first no":     {1, 3, 4, 2, 0},
		"second no":    {4, 3},
	}
	for want, picked := range cases {
		if got := order(picked...); got != want {
			t.Errorf("%v: %q, want %q", picked, got, want)
		}
	}
}

// The reason says which get or list it was, so that it can be found in the file.
func TestReason(t *testing.T) {
	m := build(t, row1())
	m.tamper(t, 0, oneGet, sets, "web", gone)
	reason := m.judge().Steps[0].Confirmed.Reason
	for _, part := range []string{"get", sets, "302200000", "web"} {
		if !strings.Contains(reason, part) {
			t.Errorf("%q lacks %q", reason, part)
		}
	}
	report := m.judge()
	if slices.ContainsFunc(report.Steps[1:], func(s StepReport) bool { return s.Confirmed.Reason != "" }) {
		t.Error("a reason with a yes")
	}
}
