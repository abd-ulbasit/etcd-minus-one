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

// Row 1 is judged the same in format 2, which also says when each key was created.
func TestRow1InFormat2(t *testing.T) {
	for variant, build := range good {
		want, err1 := Check(build(), wants[variant])
		l := inFormat2(build())
		write(t, l)
		got, err2 := CheckRow(l, row(1), variant)
		if err1 != nil || err2 != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, %v\ngot  %+v\nwant %+v", variant, err1, err2, got, want)
		}
	}
}

// format2 is inFormat2 as an edit.
func format2(l *record.Log) { *l = inFormat2(*l) }

// inFormat2 gives a format 1 log what format 2 adds: the revision at which each key was
// created, the call of each unary message and how etcd ended each stream.
func inFormat2(l record.Log) record.Log {
	created := map[string]int64{ghost: ghostPut.Revision, keep: 2}
	add := func(events record.Events) {
		for i, e := range events {
			events[i].Created = record.Number{Set: true}
			if e.Type == record.EventPut {
				events[i].Created.N = created[e.Key]
			}
		}
	}
	l.Run.Format = record.Format2
	methods := map[int]string{}
	for i, line := range l.Lines {
		switch m := line.(type) {
		case record.Open:
			methods[m.Stream] = m.Method
		case record.Close:
			m.Ending = &record.Ending{TIn: m.T, StatusIn: m.Status}
			l.Lines[i] = m
		case record.Message:
			if m.WatchResponse != nil {
				add(m.EventsIn)
				add(m.EventsOut)
			} else if methods[m.Stream] != methodWatch {
				m.CallIn = callOf(methods[m.Stream], m.Dir)
				m.CallOut = m.CallIn
				l.Lines[i] = m
			}
		}
	}
	return l
}

func callOf(method, dir string) *record.Call {
	if dir == record.DirResponse {
		return &record.Call{CallAnswer: &record.CallAnswer{Revision: 1}}
	}
	r := &record.CallRequest{Op: record.CallRange, Key: ghost, Condition: record.Number{Set: true, N: -1}}
	if method == methodCompact {
		r.Op, r.Key = record.CallCompact, ""
	}
	return &record.Call{CallRequest: r}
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

// ended is closedAt in format 2, which also says how etcd ended the stream.
func ended(stream int, t float64) record.Close {
	c := closedAt(stream, t)
	c.Ending = &record.Ending{TIn: c.T, StatusIn: c.Status}
	return c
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
