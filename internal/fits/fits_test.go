package fits

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

func of(d time.Duration) *time.Duration { return &d }

// atTheLimits is a run of each kind whose numbers are just inside every limit.
func atTheLimits() []Run {
	up := of(3 * time.Minute)
	return []Run{
		{Wanted: Wanted{4, fired.Twin}, Folder: true, Up: up, Held: of(3*time.Second - time.Microsecond),
			HalfSecond: of(500 * time.Millisecond)},
		{Wanted: Wanted{7, fired.Break}, Folder: true, Up: up},
		{Wanted: Wanted{1, fired.Clean}, Folder: true, Up: up},
	}
}

var room = Machine{Samples: 1, Memory: 2_000_000_000, Disk: 5_000_000_000}

func TestTheLimits(t *testing.T) {
	if lines, ok := Report(atTheLimits(), room); ok != Fits || lines[len(lines)-1] != "fits" {
		t.Fatalf("on the limits: %q", lines)
	}
	cases := []struct {
		want   string
		change func([]Run, *Machine)
	}{
		{"cannot tell: one run folder (row1 clean)", func(r []Run, _ *Machine) { r[2].Folder = false }},
		{"does not fit: cluster up in 3 minutes (row4 twin)", func(r []Run, _ *Machine) { r[0].Up = of(3*time.Minute + time.Second) }},
		{"cannot tell: cluster up in 3 minutes (row1 clean)", func(r []Run, _ *Machine) { r[2].Up = nil }},
		{"does not fit: held under 3 seconds (row4 twin)", func(r []Run, _ *Machine) { r[0].Held = of(3 * time.Second) }},
		{"cannot tell: held under 3 seconds (row4 twin)", func(r []Run, _ *Machine) { r[0].Held = nil }},
		{"does not fit: half second (row4 twin)", func(r []Run, _ *Machine) { r[0].HalfSecond = of(500*time.Millisecond - time.Microsecond) }},
		{"does not fit: half second (row4 twin)", func(r []Run, _ *Machine) { r[0].HalfSecond = of(-time.Second) }},
		{"cannot tell: half second (row4 twin)", func(r []Run, _ *Machine) { r[0].HalfSecond = nil }},
		{"does not fit: 2 GB of memory free", func(_ []Run, m *Machine) { m.Memory-- }},
		{"does not fit: 5 GB of disk free", func(_ []Run, m *Machine) { m.Disk-- }},
		{"does not fit: 2 GB of memory free, 5 GB of disk free", func(_ []Run, m *Machine) { *m = Machine{} }},
		// What was measured decides, also when something is missing.
		{"does not fit: 5 GB of disk free", func(r []Run, m *Machine) { r[0].Folder, m.Disk = false, 1 }},
	}
	for _, c := range cases {
		runs, machine := atTheLimits(), room
		c.change(runs, &machine)
		lines, answer := Report(runs, machine)
		if got := lines[len(lines)-1]; got != c.want || !strings.HasPrefix(got, string(answer)+": ") {
			t.Errorf("want %q, found %q %q", c.want, answer, got)
		}
	}
	if _, answer := Report(nil, room); answer != CannotTell {
		t.Errorf("no run at all: %s", answer)
	}
}

// The log of the workflow is public. The lines are numbers and these words, and nothing else.
func TestTheLines(t *testing.T) {
	runs := atTheLimits()
	runs = append(runs, Run{Wanted: Wanted{4, fired.Break}, Folder: true, HalfSecond: of(499 * time.Millisecond)})
	lines, _ := Report(runs, Machine{Samples: 2, Memory: 13_150_000_000, Disk: 84_980_000_000})
	want := []string{
		"row4 twin: up 180 s, held 3.000 s, half second 0.500 s",
		"row7 break: up 180 s",
		"row1 clean: up 180 s",
		"row4 break: up not read, half second 0.499 s",
		"smallest half second: 0.499 s",
		"machine, 2 samples: at least 13.15 GB of memory and 84.98 GB of disk free",
		"cannot tell: cluster up in 3 minutes (row4 break)",
		"does not fit: half second (row4 break)",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("found:\n%s", strings.Join(lines, "\n"))
	}
	if regexp.MustCompile(`(?i)accept|refus|judge|yes\b`).MatchString(strings.Join(lines, "\n")) {
		t.Error("a word about the verdict")
	}
}

func TestWhichRunsHaveWhichNumbers(t *testing.T) {
	for _, row := range []int{1, 4, 5, 7} {
		for _, variant := range []fired.Variant{fired.Break, fired.Twin, fired.Clean} {
			w := Wanted{row, variant}
			if w.holds() != (variant == fired.Twin && row != 7) ||
				w.hasHalfSecond() != (row == 4 && variant != fired.Clean) {
				t.Errorf("%s: %t %t", w, w.holds(), w.hasHalfSecond())
			}
		}
	}
}

func TestParseWanted(t *testing.T) {
	if w, err := ParseWanted("7:clean"); err != nil || w != (Wanted{7, fired.Clean}) {
		t.Errorf("%v %v", w, err)
	}
	for _, bad := range []string{"", "4", "2:break", "x:break", "4:brake", "4:break:1"} {
		if _, err := ParseWanted(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}
