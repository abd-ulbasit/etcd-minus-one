package clusterverdict

// The planted mistakes: each changes one thing in a good run.

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// judged judges a good run after one change to its files.
func judged(t testing.TB, number int, variant fired.Variant, id string, edit func(*fixture)) Run {
	t.Helper()
	f := newFixture(number, variant, id)
	f.build()
	if edit != nil {
		edit(f)
	}
	dir := filepath.Join(t.TempDir(), "run")
	f.writeTo(t, dir)
	return Judge(dir)
}

// refusedWith wants the run refused, each refusal to name the folder, and each of the words in one.
func refusedWith(t *testing.T, name string, run Run, words ...string) {
	t.Helper()
	all := strings.Join(run.Refusals, "\n")
	if run.Accepted {
		t.Errorf("%s: accepted", name)
	}
	for _, refusal := range run.Refusals {
		if !strings.HasPrefix(refusal, run.Dir+": ") {
			t.Errorf("%s: no folder in %q", name, refusal)
		}
	}
	for _, w := range words {
		if !strings.Contains(all, w) {
			t.Errorf("%s: want %q, got %q", name, w, run.Refusals)
		}
	}
}

// editRound changes the first round of the step that counts for every question.
func (f *fixture) editRound(step int, edit func(*record.Round)) {
	from := []float64{0, f.times.apiReady, f.times.kubeletReady}[step-1] + 200
	for i, line := range f.cluster {
		if r, ok := line.(record.Round); ok && r.Start >= at(from) {
			edit(&r)
			f.cluster[i] = r
			return
		}
	}
	panic("no such round")
}

// The three wrong answers, each to one question alone.
var wrong = map[int]func(*record.Round){
	// A list of the row's object lacks its marks.
	1: func(r *record.Round) {
		items := slices.Clone(r.Before.Objects.Items)
		items[0].Marks = []string{}
		r.Before.Objects.Items = items
	},
	// keep runs with another mark.
	5: func(r *record.Round) {
		items := slices.Clone(r.Node.Items)
		items[0].Mark = "w9"
		r.Node.Items = items
	},
	// The get shows another object of that name.
	6: func(r *record.Round) {
		gets := slices.Clone(r.Gets)
		o := *gets[0].Object
		o.UID = "u-other"
		gets[0].Object = &o
		r.Gets = gets
	},
}

// noReading makes a step one that cannot be judged: what the node runs was not read.
func noReading(r *record.Round) {
	r.Node = record.NodeReading{Asked: record.Asked{Start: r.Node.Start, End: r.Node.End, Error: "crictl failed"}}
}
