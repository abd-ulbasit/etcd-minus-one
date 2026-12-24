package fired

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func TestGoodLogsPass(t *testing.T) {
	compacted := []int64{at(200.2), at(300.2)}
	for variant, want := range map[Variant]Report{
		Break: {Revision: 5, FirstSeen: at(5), Compactions: compacted},
		Twin: {Revision: 5, FirstSeen: at(5), Compactions: compacted, Got: []Got{
			{Stream: 1, T: at(7.001)}, {Stream: 2, T: at(7.001)}, {Stream: 3, T: at(100) + 10}}},
		Clean: {Revision: 5, FirstSeen: at(5), Compactions: compacted, Got: []Got{{Stream: 1, T: at(5) + 10}}},
	} {
		got, err := Check(good[variant](), wants[variant])
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v\ngot  %+v\nwant %+v", variant, err, got, want)
		}
	}
}

// position is where the response of this stream and pos is in the lines.
func position(l *record.Log, stream, pos int) int {
	for i, line := range l.Lines {
		m, ok := line.(record.Message)
		if ok && m.Dir == record.DirResponse && m.Stream == stream && m.Pos == pos {
			return i
		}
	}
	panic("no such response")
}

type edit func(*record.Log)

// change edits one response.
func change(stream, pos int, f func(*record.Message)) edit {
	return func(l *record.Log) {
		i := position(l, stream, pos)
		m := l.Lines[i].(record.Message)
		f(&m)
		l.Lines[i] = m
	}
}

func replace(stream, pos int, with record.Message) edit {
	return change(stream, pos, func(m *record.Message) { *m = with })
}

func add(lines ...record.LogLine) edit {
	return func(l *record.Log) { l.Lines = append(l.Lines, lines...) }
}

// without drops every line that drop picks.
func without(drop func(record.LogLine) bool) edit {
	return func(l *record.Log) {
		var rest []record.LogLine
		for _, line := range l.Lines {
			if !drop(line) {
				rest = append(rest, line)
			}
		}
		l.Lines = rest
	}
}

func unsent(m *record.Message) { m.TOut, m.HashOut = 0, "" }

func both(edits ...edit) edit {
	return func(l *record.Log) {
		for _, e := range edits {
			e(l)
		}
	}
}

// broken is one log that must be refused, with words from the rule that refuses it.
type broken struct {
	name    string
	variant Variant
	edit    edit
	rule    string
}

func refuses(t *testing.T, cases []broken) {
	t.Helper()
	for _, c := range cases {
		l := good[c.variant]()
		c.edit(&l)
		report, err := Check(l, wants[c.variant])
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: want refusal by %q, got %v", c.name, c.rule, err)
		}
		if !reflect.DeepEqual(report, Report{}) {
			t.Errorf("%s: a refused log still gave a report: %+v", c.name, report)
		}
	}
}

func TestWantMustMakeSense(t *testing.T) {
	for name, want := range map[string]Want{
		"no variant":                {Target: target},
		"unknown variant":           {Variant: "row", Target: target},
		"no target":                 {Variant: Clean},
		"no key":                    {Variant: Clean, Target: "DELETE:"},
		"unknown type":              {Variant: Clean, Target: "DROP:/k"},
		"twin without delay":        {Variant: Twin, Target: target},
		"twin with 3 seconds":       {Variant: Twin, Target: target, Late: 3 * time.Second},
		"break with a delay":        {Variant: Break, Target: target, Late: time.Second},
		"clean with a delay":        {Variant: Clean, Target: target, Late: time.Second},
		"delay below a microsecond": {Variant: Twin, Target: target, Late: 1},
	} {
		if _, err := Check(goodClean(), want); err == nil || !strings.Contains(err.Error(), "what is wanted") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Each limit, hit exactly: a delay of one microsecond is a delay, and a message may leave in the
// microsecond it arrived.
func TestOnTheLimitIsAccepted(t *testing.T) {
	if _, _, err := checkWant(Want{Variant: Twin, Target: target, Late: time.Microsecond}); err != nil {
		t.Error(err)
	}
	l := goodClean()
	change(1, 3, func(m *record.Message) { m.TOut = m.TIn })(&l)
	if _, err := Check(l, wants[Clean]); err != nil {
		t.Error(err)
	}
}

// The change need not be the first event of its message.
func TestTheTargetBehindAnotherEventIsFound(t *testing.T) {
	l := goodClean()
	other := record.Event{Type: record.EventPut, Key: keep, Revision: 4}
	replace(1, 3, answer(1, 3, 5, 5, other, ghostDelete))(&l)
	if report, err := Check(l, wants[Clean]); err != nil || report.Revision != 5 {
		t.Errorf("%+v, %v", report, err)
	}
}

// The flag may cut an event that has others before and behind it.
func TestRemovedFromTheMiddle(t *testing.T) {
	cut, ok := removed(record.Events{ghostPut, ghostDelete, keepPut}, record.Events{ghostPut, keepPut})
	if !ok || !reflect.DeepEqual(cut, []record.Event{ghostDelete}) {
		t.Errorf("cut %+v, %v", cut, ok)
	}
}
