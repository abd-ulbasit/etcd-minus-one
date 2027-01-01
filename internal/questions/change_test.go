package questions

import (
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestEveryRowHasItsChange(t *testing.T) {
	want := []string{record.OpDelete, record.OpUpdate, record.OpCreate, record.OpCreate, record.OpUpdate,
		record.OpCreate, record.OpCreate, record.OpUpdate, record.OpUpdate}
	for i, op := range want {
		row := rowNumber(t, i+1)
		o := play(i + 1)
		got, err := Change(o, row)
		if err != nil || got.Op != op || got.Name != ghost {
			t.Errorf("row %d: %+v, %v, want the %s", i+1, got, err, op)
		}
		r, err := readRun(o, row)
		if err != nil || r.change != got {
			t.Errorf("row %d: the questions start from %+v, Change from %+v, %v", i+1, r.change, got, err)
		}
	}
}

// The lines of a file of two writes at once may be in either order.
func TestChangeOfTwoWritesAtOnceIsTheOneThatStartedFirst(t *testing.T) {
	o := play(5)
	first, err := Change(o, rowNumber(t, 5))
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(o.Lines)
	if got, err := Change(o, rowNumber(t, 5)); err != nil || got != first {
		t.Errorf("got %+v, %v, want %+v", got, err, first)
	}
}

func TestChangeRefuses(t *testing.T) {
	create := record.Write{Start: 1, End: 2, Op: record.OpCreate, Name: ghost}
	update := record.Write{Start: 3, End: 4, Op: record.OpUpdate, Name: ghost}
	remove := record.Write{Start: 5, End: 6, Op: record.OpDelete, Name: ghost}
	cases := []struct {
		name   string
		row    int
		writes []record.Write
		want   string
	}{
		{"nothing at all", 1, nil, "ghost was never deleted"},
		{"no change", 1, []record.Write{create}, "ghost was never deleted"},
		{"another change", 1, []record.Write{create, update}, "ghost was updated at 3, where the row has it deleted"},
		{"a second create", 3, []record.Write{create, {Start: 7, Op: record.OpCreate, Name: ghost}},
			"ghost was created at 7, after the last write that row 3 has"},
		{"a write behind the last", 1, []record.Write{create, remove, {Start: 7, Op: record.OpCreate, Name: ghost}},
			"after the last write"},
		{"only one of two updates", 5, []record.Write{create, update}, "ghost was never updated"},
	}
	for _, c := range cases {
		var o record.Observation
		for _, w := range c.writes {
			o.Lines = append(o.Lines, w)
		}
		got, err := Change(o, rowNumber(t, c.row))
		if got != (record.Write{}) || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %+v, %v", c.name, got, err)
		}
	}
	none := rows.Row{Number: 1, Steps: []rows.Step{rows.Get}}
	only := record.Observation{Lines: []record.ObservationLine{create}}
	if _, err := Change(only, none); err == nil || !strings.Contains(err.Error(), "no step") {
		t.Errorf("a row that changes nothing: %v", err)
	}
}
