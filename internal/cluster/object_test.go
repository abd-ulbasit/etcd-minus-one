package cluster

import (
	"math/big"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The rule for one object and one answer, at the edges of its times. Numbers here are plain
// microseconds. The answer is asked at 1000 and here at 2000.

func writeOf(version string, asked, confirmed int64, isGone bool) Write {
	return Write{pods, "a", version, asked, confirmed, isGone}
}

func judgeOne(t *testing.T, shown string, writes ...Write) verdict {
	t.Helper()
	r := &run{history: map[id][]written{}}
	if err := r.addWrites(writes); err != nil {
		t.Fatal(err)
	}
	var object *record.Object
	if shown != "" {
		object = &record.Object{Name: "a", Version: shown, Marks: []string{}}
	}
	return r.judgeObject(id{pods, "a"}, 1000, 2000, object).Verdict
}

func TestObjectAtTheEdges(t *testing.T) {
	made := writeOf("10", 100, 200, false)
	cases := []struct {
		name   string
		shown  string
		writes []Write
		want   verdict
	}{
		{"never written, not shown", "", nil, Y},
		{"never written, shown", "10", nil, C},
		{"confirmed before it was asked", "", []Write{writeOf("10", 100, 999, false)}, N},
		{"confirmed as it was asked", "", []Write{writeOf("10", 100, 1000, false)}, Y},
		{"confirmed as it was asked, shown", "10", []Write{writeOf("10", 100, 1000, false)}, Y},
		{"under way, not shown", "", []Write{writeOf("10", 1999, 3000, false)}, Y},
		{"under way, shown", "10", []Write{writeOf("10", 1999, 3000, false)}, Y},
		{"begun when it came back", "10", []Write{writeOf("10", 2000, 3000, false)}, N},
		{"an update under way, old", "10", []Write{made, writeOf("20", 900, 1100, false)}, Y},
		{"an update under way, new", "20", []Write{made, writeOf("20", 900, 1100, false)}, Y},
		{"a newer one confirmed before", "10", []Write{made, writeOf("20", 300, 999, false)}, N},
		{"a newer one confirmed as it was asked", "10", []Write{made, writeOf("20", 300, 1000, false)}, Y},
		{"a version begun just before it came back", "20", []Write{made, writeOf("20", 1999, 3000, false)}, Y},
		{"a version begun as it came back", "20", []Write{made, writeOf("20", 2000, 3000, false)}, N},
		{"removed, not shown", "", []Write{made, writeOf("20", 300, 400, true)}, Y},
		{"removed, shown", "10", []Write{made, writeOf("20", 300, 400, true)}, N},
		{"removal under way, not shown", "", []Write{made, writeOf("20", 1999, 3000, true)}, Y},
		{"removal under way, shown", "10", []Write{made, writeOf("20", 1999, 3000, true)}, Y},
		{"removal begun as it came back, not shown", "", []Write{made, writeOf("20", 2000, 3000, true)}, N},
		{"made again under way", "30", []Write{made, writeOf("20", 300, 400, true), writeOf("30", 1999, 3000, false)}, Y},
		{"made again under way, the old one", "10",
			[]Write{made, writeOf("20", 300, 400, true), writeOf("30", 1999, 3000, false)}, N},
		{"made again as it came back", "30",
			[]Write{made, writeOf("20", 300, 400, true), writeOf("30", 2000, 3000, false)}, N},
		{"made again and confirmed, not shown", "",
			[]Write{made, writeOf("20", 300, 400, true), writeOf("30", 500, 600, false)}, N},
		{"made again, confirmed as it was asked, not shown", "",
			[]Write{made, writeOf("20", 300, 400, true), writeOf("30", 500, 1000, false)}, Y},
		{"a version no write has", "11", []Write{made}, C},
		{"lower than every write, and unknown", "9", []Write{made}, C},
		{"only a removal has the number", "20", []Write{made, writeOf("20", 300, 400, true)}, C},
		{"a number twice, both fine", "10", []Write{made, writeOf("10", 150, 300, false)}, Y},
		{"a number twice, neither fine", "10",
			[]Write{made, writeOf("10", 300, 400, false), writeOf("20", 500, 600, false)}, N},
		{"a number twice", "10", []Write{made, writeOf("10", 300, 400, false)}, C},
		{"a number twice, the second begun as it came back", "10", []Write{made, writeOf("10", 2000, 3000, false)}, Y},
		{"a number twice, begun as it came back, listed first", "10", []Write{writeOf("10", 2000, 3000, false), made}, Y},
		{"999 after 1000", "999", []Write{writeOf("999", 100, 200, false), writeOf("1000", 300, 400, false)}, N},
		{"1000 after 999", "1000", []Write{writeOf("999", 100, 200, false), writeOf("1000", 300, 400, false)}, Y},
		{"a number longer than 64 bits", "100000000000000000000",
			[]Write{writeOf("99999999999999999999", 100, 200, false), writeOf("100000000000000000000", 300, 400, false)}, Y},
		{"not a number", "x", []Write{made}, C},
	}
	for _, c := range cases {
		if got := judgeOne(t, c.shown, c.writes...); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Times say which of two writes came later when they did not overlap, and numbers when they did.
func TestLater(t *testing.T) {
	write := func(number, asked, confirmed int64) written {
		return written{Write{Asked: asked, Confirmed: confirmed}, big.NewInt(number)}
	}
	first := write(20, 100, 200)
	cases := []struct {
		name string
		v    written
		want bool
	}{
		{"asked after it was confirmed, lower number", write(10, 201, 300), true},
		{"asked as it was confirmed, lower number", write(10, 200, 300), false},
		{"asked as it was confirmed, higher number", write(30, 200, 300), true},
		{"overlapping, higher", write(30, 150, 300), true},
		{"overlapping, the same", write(20, 150, 300), false},
		{"confirmed as it was asked, higher", write(30, 50, 100), true},
		{"confirmed before it was asked, higher", write(30, 50, 99), false},
	}
	for _, c := range cases {
		if got := later(c.v, first); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
