package follow

import (
	"maps"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func event(typ, name, version string) record.Watch {
	return record.Watch{T: 1, Watch: 1, Type: typ, Name: name, Version: version}
}

// start is the copy after a list that showed keep at 10 and ghost at 11.
func start() *Follower {
	return New(record.Objects{{Name: "keep", Version: "10"}, {Name: "ghost", Version: "11"}}, "11")
}

func TestApply(t *testing.T) {
	added := event(record.TypeAdded, "new", "12")
	modified := event(record.TypeModified, "keep", "12")
	deleted := event(record.TypeDeleted, "ghost", "12")
	cases := []struct {
		name  string
		lines []record.Watch
		want  map[string]string
		at    string
	}{
		{"the list alone", nil, map[string]string{"keep": "10", "ghost": "11"}, "11"},
		{"added", []record.Watch{added}, map[string]string{"keep": "10", "ghost": "11", "new": "12"}, "12"},
		{"modified", []record.Watch{modified}, map[string]string{"keep": "12", "ghost": "11"}, "12"},
		{"deleted", []record.Watch{deleted}, map[string]string{"keep": "10"}, "12"},
		{
			"bookmark moves only the version",
			[]record.Watch{event(record.TypeBookmark, "", "20")},
			map[string]string{"keep": "10", "ghost": "11"}, "20",
		},
		{
			"delete of an object it does not have",
			[]record.Watch{event(record.TypeDeleted, "never", "12")},
			map[string]string{"keep": "10", "ghost": "11"}, "12",
		},
		{
			"an update after the delete brings the object back",
			[]record.Watch{deleted, event(record.TypeModified, "ghost", "13")},
			map[string]string{"keep": "10", "ghost": "13"}, "13",
		},
		{"added again after a delete", []record.Watch{added, deleted, added}, map[string]string{"keep": "10", "new": "12"}, "12"},
		{"the same event twice in a row", []record.Watch{added, added}, map[string]string{"keep": "10", "ghost": "11", "new": "12"}, "12"},
		{
			"added while it is already there",
			[]record.Watch{event(record.TypeAdded, "keep", "12")},
			map[string]string{"keep": "12", "ghost": "11"}, "12",
		},
		{
			"a late event is applied, even if it goes back",
			[]record.Watch{event(record.TypeModified, "keep", "15"), modified},
			map[string]string{"keep": "12", "ghost": "11"}, "12",
		},
		{
			// Update and delete swapped: the PRD's row 2. A follower that refused this would hide it.
			"a late update brings a deleted object back",
			[]record.Watch{event(record.TypeDeleted, "ghost", "13"), event(record.TypeModified, "ghost", "12")},
			map[string]string{"keep": "10", "ghost": "12"}, "12",
		},
		{
			"a late delete removes a newer object",
			[]record.Watch{event(record.TypeModified, "ghost", "15"), deleted},
			map[string]string{"keep": "10"}, "12",
		},
		{
			"a late add is applied",
			[]record.Watch{event(record.TypeModified, "keep", "15"), added},
			map[string]string{"keep": "15", "ghost": "11", "new": "12"}, "12",
		},
		{
			"an older bookmark goes back",
			[]record.Watch{event(record.TypeBookmark, "", "20"), event(record.TypeBookmark, "", "15")},
			map[string]string{"keep": "10", "ghost": "11"}, "15",
		},
		{
			// "You are up to date" is said, then the change that was held back arrives: the PRD's row 4.
			"a change at or below a bookmark is applied",
			[]record.Watch{event(record.TypeBookmark, "", "13"), deleted, event(record.TypeModified, "keep", "13")},
			map[string]string{"keep": "13"}, "13",
		},
		{
			"a change at or below the list's version is applied",
			[]record.Watch{event(record.TypeModified, "gone", "9"), event(record.TypeDeleted, "ghost", "11")},
			map[string]string{"keep": "10", "gone": "9"}, "11",
		},
		{
			"a delete at the version it has removes the object",
			[]record.Watch{event(record.TypeDeleted, "ghost", "11")},
			map[string]string{"keep": "10"}, "11",
		},
		{
			// The recording's reader does not refuse this line, so it must do no harm here.
			"a bookmark with a name changes no object",
			[]record.Watch{event(record.TypeBookmark, "ghost", "20")},
			map[string]string{"keep": "10", "ghost": "11"}, "20",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := start()
			for _, line := range c.lines {
				if err := f.Apply(line); err != nil {
					t.Fatal(err)
				}
			}
			if got := f.Copy(); !maps.Equal(got, c.want) || f.At() != c.at {
				t.Errorf("copy %v at %q, want %v at %q", got, f.At(), c.want, c.at)
			}
		})
	}
}

// Lines that are no change are refused, and leave the copy alone.
func TestApplyRefuses(t *testing.T) {
	for _, typ := range []string{record.TypeOpen, record.TypeClosed, record.TypeError, "RENAMED", ""} {
		t.Run(typ, func(t *testing.T) {
			f := start()
			err := f.Apply(event(typ, "ghost", "99"))
			if err == nil || !strings.Contains(err.Error(), `"`+typ+`"`) || !strings.Contains(err.Error(), `"99"`) {
				t.Errorf("error %v, want one that names type %q and version 99", err, typ)
			}
			if !maps.Equal(f.Copy(), start().Copy()) || f.At() != "11" {
				t.Errorf("the refused line changed the copy to %v at %q", f.Copy(), f.At())
			}
		})
	}
}

func TestNewFromNothing(t *testing.T) {
	f := New(nil, "5")
	if got := f.Copy(); got == nil || len(got) != 0 || f.At() != "5" {
		t.Fatalf("copy %v at %q, want an empty map at 5", got, f.At())
	}
	if err := f.Apply(event(record.TypeAdded, "keep", "6")); err != nil {
		t.Fatal(err)
	}
}

func TestCopyCannotBeChangedFromOutside(t *testing.T) {
	list := record.Objects{{Name: "keep", Version: "10"}}
	f := New(list, "10")
	list[0].Version = "changed"
	got := f.Copy()
	got["keep"] = "changed"
	got["extra"] = "1"
	if want := map[string]string{"keep": "10"}; !maps.Equal(f.Copy(), want) {
		t.Errorf("copy %v, want %v", f.Copy(), want)
	}
}
