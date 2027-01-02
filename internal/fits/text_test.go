package fits

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
)

func TestUps(t *testing.T) {
	log := "runs: about 15 minutes\nrow4-break: the cluster started\nrow4-break: the cluster done in 61s\n" +
		"row4-twin: the cluster done in 181s\nrow4-twin: the cluster done in 60s\n" +
		"row7-twin: the cluster done in 60s\nrow7-twin: the cluster done in 181s\n" +
		"row4-clean: the alerts done in 5s\n see row4-clean: the cluster done in 1s\nrow2-break: the cluster done in 1s\n"
	want := map[Wanted]time.Duration{{4, fired.Break}: 61 * time.Second, {4, fired.Twin}: 181 * time.Second,
		{7, fired.Twin}: 181 * time.Second}
	if got := Ups(log); !maps.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestParseMachine(t *testing.T) {
	m, err := ParseMachine("3000000 9000000\n2000000 8000000\n2500000 9500000\n")
	if err != nil || m != (Machine{Samples: 3, Memory: 2_048_000_000, Disk: 8_192_000_000}) {
		t.Errorf("%+v, %v", m, err)
	}
	for _, bad := range []string{"", "\n", "1\n", "1 2 3\n", "1 2\n\n", "-1 2\n", "1 x\n", "1 99999999999999999\n"} {
		if _, err := ParseMachine(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}

// The message says which line of the samples is bad.
func TestTheBadSampleIsNamed(t *testing.T) {
	for _, text := range []string{"1 2\n1\n", "1 2\n1 x\n"} {
		if _, err := ParseMachine(text); err == nil || !strings.Contains(err.Error(), "sample 2") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func FuzzUps(f *testing.F) {
	f.Add("row4-break: the cluster done in 61s\n")
	f.Fuzz(func(t *testing.T, log string) {
		for w, up := range Ups(log) {
			if _, err := ParseWanted(argument(w)); err != nil || up < 0 {
				t.Errorf("%s %s", w, up)
			}
		}
	})
}

func FuzzParseMachine(f *testing.F) {
	f.Add("3000000 9000000\n")
	f.Fuzz(func(t *testing.T, text string) {
		m, err := ParseMachine(text)
		// An accepted text has a sample, and no less than nothing is free: a number that wrapped
		// around would be.
		if err == nil && (m.Samples < 1 || m.Memory >= 1<<60 || m.Disk >= 1<<60) {
			t.Errorf("%+v", m)
		}
	})
}

// argument is a run as run.sh takes it.
func argument(w Wanted) string { return string(rune('0'+w.Row)) + ":" + string(w.Variant) }
