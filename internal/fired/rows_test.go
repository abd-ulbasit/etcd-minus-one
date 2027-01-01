package fired

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestGoodLogsOfTheRowsPass(t *testing.T) {
	revisions := map[int]int64{1: 5, 2: 5, 3: 4, 4: 4, 5: 5, 6: 4, 7: 4, 8: 4, 9: 5}
	for number, variants := range goodRows {
		for variant, build := range variants {
			l := build()
			write(t, l)
			report, err := CheckRow(l, row(number), variant)
			if err != nil || report.Revision != revisions[number] {
				t.Errorf("row %d, %s: %v, %+v", number, variant, err, report)
			}
		}
	}
}

// Row 1 asks the same whether it is named by its row or by what is wanted.
func TestRow1ByItsRow(t *testing.T) {
	for variant, build := range good {
		want, err1 := Check(build(), wants[variant])
		got, err2 := CheckRow(build(), row(1), variant)
		if err1 != nil || err2 != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, %v\ngot  %+v\nwant %+v", variant, err1, err2, got, want)
		}
	}
}

// planted is one good log of a row with one mistake, and words from the rule that must refuse it.
type planted struct {
	name    string
	row     int
	variant Variant
	edit    edit
	rule    string
}

func refusesRows(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodRows[c.row][c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		report, err := CheckRow(l, row(c.row), c.variant)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: want refusal by %q, got %v", c.name, c.rule, err)
		}
		if !reflect.DeepEqual(report, Report{}) {
			t.Errorf("%s: a refused log still gave a report: %+v", c.name, report)
		}
	}
}

func accepts(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodRows[c.row][c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		if _, err := CheckRow(l, row(c.row), c.variant); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// mustBeWritable says that minus could write the edited log: a refusal of another file proves
// nothing about a run, and an accepted one must be a file that can be read.
func mustBeWritable(t *testing.T, name string, l record.Log) {
	t.Helper()
	if err := writeTo(io.Discard, l); err != nil {
		t.Errorf("%s: minus could not write this log: %v", name, err)
	}
}

// arrives moves one response to arrive at second in and leave at second out.
func arrives(stream, pos int, in, out float64) edit {
	return change(stream, pos, func(m *record.Message) { m.TIn, m.TOut = at(in), at(out) })
}

func did(stream, pos int, mark string) edit {
	return change(stream, pos, func(m *record.Message) { m.Did = mark })
}

func out(stream, pos int, events ...record.Event) edit {
	return change(stream, pos, func(m *record.Message) { m.EventsOut = events })
}

func drop(stream, pos int) edit {
	return without(func(line record.LogLine) bool {
		m, ok := line.(record.Message)
		return ok && m.Dir == record.DirResponse && m.Stream == stream && m.Pos == pos
	})
}
