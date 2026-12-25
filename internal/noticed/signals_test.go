package noticed

import (
	"cmp"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The delete starts at 13:00:00 and the restart 20 minutes later.
var (
	deleted   = time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	restarted = deleted.Add(20 * time.Minute)
)

func at(seconds int) int64 { return deleted.Add(time.Duration(seconds) * time.Second).UnixMicro() }

// window is that of the run of these tests, and runID its ID.
func window() Window { return Window{Change: "delete", From: at(0), To: at(1200)} }

const runID = "r1"

func sample(seconds int, name, value string) record.Metric {
	return record.Metric{T: at(seconds), Name: name, Value: value}
}

// metrics puts the lines among readings of a counter that stays the same, one a minute from 30
// seconds before the delete to the restart.
func metrics(lines ...record.Metric) record.Metrics {
	var all []record.Metric
	for seconds := -30; seconds <= 1200; seconds += 60 {
		all = append(all, sample(seconds, "up_total", "1"))
	}
	all = append(all, lines...)
	slices.SortStableFunc(all, func(a, b record.Metric) int { return cmp.Compare(a.T, b.T) })
	return record.Metrics{Run: record.Run{ID: "r1"}, Lines: all}
}

// The log starts before the delete and ends after the restart began.
const (
	before = "I1223 12:59:00.000000   100 server.go:151] Version: v1.37.0\n"
	after  = "I1223 13:20:00.500000   100 controller.go:1] \"Shutting down controller\"\n"
)

func find(t *testing.T, m record.Metrics, log string) Set {
	t.Helper()
	set, err := Signals(runID, window(), m, strings.NewReader(before+log+after))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestCounters(t *testing.T) {
	cases := []struct {
		name  string
		lines []record.Metric
		grew  bool
	}{
		{"grew", []record.Metric{sample(-20, "a_total", "1"), sample(10, "a_total", "2")}, true},
		{"a histogram's count", []record.Metric{sample(-20, "a_count", "1"), sample(10, "a_count", "2")}, true},
		{"new between delete and restart", []record.Metric{sample(10, "a_total", "1")}, true},
		{"new but still 0", []record.Metric{sample(10, "a_total", "0")}, false},
		{"did not change", []record.Metric{sample(-20, "a_total", "1")}, false},
		{"grew before the delete", []record.Metric{sample(-20, "a_total", "1"), sample(-10, "a_total", "2")}, false},
		{"read at the delete", []record.Metric{sample(-20, "a_total", "1"), sample(0, "a_total", "2")}, false},
		{"fell", []record.Metric{sample(-20, "a_total", "3"), sample(10, "a_total", "2")}, false},
		{"a gauge", []record.Metric{sample(10, "a", "2")}, false},
		{"a histogram's sum", []record.Metric{sample(10, "a_sum", "2")}, false},
		{"a bucket", []record.Metric{sample(10, "a_bucket", "2")}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			set := find(t, metrics(c.lines...), "")
			signal := Signal{Kind: Metric, Name: c.lines[0].Name}
			if set[signal] != c.grew || len(set) > 1 {
				t.Fatalf("got %v, want grew %v", set, c.grew)
			}
		})
	}
}

func TestCounterAfterTheRestartDoesNotCount(t *testing.T) {
	m := metrics(sample(-20, "a_total", "1"))
	m.Lines = append(m.Lines, sample(1201, "a_total", "9"), sample(1202, "b_total", "9"))
	if set := find(t, m, ""); len(set) != 0 {
		t.Fatalf("got %v", set)
	}
}

func TestSeriesAreToldApartByLabels(t *testing.T) {
	failure, success := sample(10, "a_total", "1"), sample(-20, "a_total", "5")
	failure.Labels, success.Labels = `s="failure"`, `s="success"`
	want := Set{{Kind: Metric, Name: "a_total", Labels: `s="failure"`}: true}
	if got := find(t, metrics(success, failure), ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

// header is a klog line's start, so many seconds after the delete.
func header(level string, seconds int, thread string) string {
	clock := deleted.Add(time.Duration(seconds) * time.Second)
	return level + clock.Format("0102 15:04:05.000000") + " " + thread + " "
}

func TestLogLines(t *testing.T) {
	failed := `checker.go:108] "Cache consistency check failed" resourceVersion="294" etcdDigest="3da438704a2354b7"`
	same := `checker.go:108] "Cache consistency check failed" resourceVersion="3" etcdDigest="749807f48a3c45ac"`
	want := Set{{Kind: LogLine, Name: `E checker.go:#] "Cache consistency check failed" resourceVersion="#" etcdDigest="#"`}: true}
	for name, log := range map[string]string{
		"one":                      header("E", 10, "  10427") + failed + "\n",
		"another time and numbers": header("E", 900, "7") + same + "\n",
		"twice":                    header("E", 10, "1") + failed + "\n" + header("E", 11, "1") + same + "\n",
		"with more lines below":    header("E", 10, "1") + failed + "\n\t> goroutine 1 [running]:\nE broken\n",
	} {
		if got := find(t, metrics(), log); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestLogLevelsAndWindow(t *testing.T) {
	cases := []struct {
		level   string
		seconds int
		counts  bool
	}{
		{"W", 0, true}, {"E", 1200, true}, {"F", 5, true}, {"I", 5, false},
		{"W", -1, false}, {"E", 1201, false},
	}
	for _, c := range cases {
		log := header(c.level, c.seconds, "1") + "a.go:1] x\n"
		// Order in the file does not matter: klog's lines are not always in order of time.
		set, err := Signals(runID, window(), metrics(), strings.NewReader(after+log+before))
		if err != nil {
			t.Fatal(err)
		}
		if got := len(set) == 1; got != c.counts {
			t.Errorf("%s at %ds: got %v", c.level, c.seconds, set)
		}
	}
}

func TestNumbersInAMessage(t *testing.T) {
	for in, want := range map[string]string{
		"port 8080 took 1.5s":                        "port # took #.#s",
		"uid 0f8fad5b-d9cb-469f-a165-70867728950e x": "uid # x",
		"uid 0F8FAD5B-D9CB-469F-A165-70867728950E x": "uid # x",
		// The API server's own identity: no word boundary between "_" and the UUID.
		"lock host_02574ec1-b58c-4b32-bbf8-771e44bb2295 lost": "lock host_# lost",
		"the deadbeef stays":               "the deadbeef stays",
		"at 0xc000ab12, digest deadbeef01": "at #, digest #",
		"a facade was added, v1beta1":      "a facade was added, v#beta#",
	} {
		if got := plain(in); got != want {
			t.Errorf("plain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogOverNewYear(t *testing.T) {
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	w := Window{Change: "delete", From: end.Add(-time.Minute).UnixMicro(), To: end.Add(time.Minute).UnixMicro()}
	m := record.Metrics{Run: record.Run{ID: runID}, Lines: []record.Metric{
		{T: end.Add(-90 * time.Second).UnixMicro(), Name: "a_total", Value: "1"},
		{T: end.UnixMicro(), Name: "a_total", Value: "1"},
	}}
	log := "I1231 23:58:00.000000 1 a.go:1] start\nW0101 00:00:01.000000 1 a.go:1] x\nI0101 00:01:00.000000 1 a.go:1] stop\n"
	set, err := Signals(runID, w, m, strings.NewReader(log))
	if err != nil || len(set) != 1 {
		t.Fatalf("got %v, %v", set, err)
	}
}

// A read error is not the end of the log, even when what was read already covers the window.
func TestLogReadError(t *testing.T) {
	broken := errors.New("disk gone")
	log := io.MultiReader(strings.NewReader(before+after), iotest.ErrReader(broken))
	set, err := Signals(runID, window(), metrics(), log)
	if set != nil || !errors.Is(err, broken) {
		t.Fatalf("got %v, %v", set, err)
	}
}

// Each of these would otherwise give an empty or half set that looks like "nothing was noticed".
func TestHolesAreRefused(t *testing.T) {
	type run struct {
		w   Window
		m   record.Metrics
		log string
	}
	cases := map[string]struct {
		edit func(*run)
		want string
	}{
		"restart too early":    {func(r *run) { r.w.To = at(0) }, "not after the delete"},
		"another run":          {func(r *run) { r.m.Run.ID = "r2" }, "run r2"},
		"metrics start late":   {func(r *run) { r.m.Lines = r.m.Lines[1:] }, "before the delete"},
		"metrics stop early":   {func(r *run) { r.m.Lines = r.m.Lines[:1] }, "one after it"},
		"metric times go back": {func(r *run) { r.m.Lines = append(r.m.Lines, sample(-40, "a_total", "1")) }, "go back"},
		"a value":              {func(r *run) { r.m.Lines[1].Value = "many" }, "many"},
		"empty log":            {func(r *run) { r.log = "" }, "no log line"},
		"log starts late":      {func(r *run) { r.log = after }, "starts after the delete"},
		"log stops early":      {func(r *run) { r.log = before }, "ends before the restart"},
		"log starts inside":    {func(r *run) { r.log = header("I", 60, "1") + "a.go:1] x\n" + after }, "starts after the delete"},
		"log stops inside":     {func(r *run) { r.log = before + header("I", 120, "1") + "a.go:1] x\n" }, "ends before the restart"},
		"metrics stop soon":    {func(r *run) { r.m.Lines = r.m.Lines[:2] }, "no reading for"},
		"a hole in metrics":    {func(r *run) { r.m.Lines = slices.Delete(r.m.Lines, 5, 7) }, "no reading for"},
		"a hole at the delete": {func(r *run) { r.m.Lines[0].T = at(-200) }, "no reading for"},
		"log in a zone ahead":  {func(r *run) { r.log = strings.NewReplacer(" 12:", " 17:", " 13:", " 18:").Replace(r.log) }, "starts after"},
		"log in a zone behind": {func(r *run) { r.log = strings.NewReplacer(" 12:", " 11:", " 13:", " 12:").Replace(r.log) }, "ends before"},
		"a date that is not":   {func(r *run) { r.log += "E1345 13:00:00.000000 1 a.go:1] x\n" }, "1345"},
	}
	for name, c := range cases {
		r := run{window(), metrics(), before + after}
		c.edit(&r)
		set, err := Signals(runID, r.w, r.m, strings.NewReader(r.log))
		if set != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, %v", name, set, err)
		}
	}
}

// The reasons name the change of the row, and the window starts where it is given.
func TestAnotherKindOfChange(t *testing.T) {
	for _, change := range []string{"create", "update"} {
		w := Window{Change: change, From: at(100), To: at(1200)}
		m := metrics(sample(90, "a_total", "1"), sample(110, "b_total", "1"))
		early := header("E", 99, "1") + "a.go:1] early\n" + header("E", 100, "1") + "a.go:1] in time\n"
		set, err := Signals(runID, w, m, strings.NewReader(before+early+after))
		want := Set{{Kind: Metric, Name: "b_total"}: true, {Kind: LogLine, Name: "E a.go:#] in time"}: true}
		if err != nil || !reflect.DeepEqual(set, want) {
			t.Errorf("%s: got %v, %v", change, set, err)
		}
		if _, err := Signals(runID, w, m, strings.NewReader(after)); err == nil ||
			!strings.Contains(err.Error(), "starts after the "+change) {
			t.Errorf("%s: got %v", change, err)
		}
	}
}

// A reading at the delete is the state before it, and one at the restart still counts.
func TestReadingsAtTheEndsOfTheWindow(t *testing.T) {
	w, run := window(), record.Run{ID: runID}
	lines := []record.Metric{sample(0, "a_total", "1")}
	// Readings exactly as far apart as is still accepted.
	for seconds := 90; seconds < 1200; seconds += 90 {
		lines = append(lines, sample(seconds, "up_total", "0"))
	}
	lines = append(lines, sample(1200, "a_total", "2"))
	// All series of one reading have the same time, which is not time going back.
	lines = append(lines, sample(1200, "b_total", "1"))
	set, err := Signals(runID, w, record.Metrics{Run: run, Lines: lines}, strings.NewReader(before+after))
	want := Set{{Kind: Metric, Name: "a_total"}: true, {Kind: Metric, Name: "b_total"}: true}
	if err != nil || !reflect.DeepEqual(set, want) {
		t.Fatalf("got %v, %v", set, err)
	}
	// But a reading at the delete says nothing about what came after it.
	if _, err := Signals(runID, w, record.Metrics{Run: run, Lines: lines[:1]}, strings.NewReader(before+after)); err == nil {
		t.Fatal("metrics that stop at the delete were accepted")
	}
}

// The last reading may be 90 seconds before the restart, and no more. Silence before the last
// reading that precedes the delete does not matter.
func TestLastReadingBeforeTheRestart(t *testing.T) {
	for last, accepted := range map[int]bool{1110: true, 1109: false} {
		m := metrics()
		m.Lines = []record.Metric{sample(-900, "up_total", "1")}
		for seconds := 0; seconds < 1100; seconds += 60 {
			m.Lines = append(m.Lines, sample(seconds, "up_total", "1"))
		}
		m.Lines = append(m.Lines, sample(last, "up_total", "1"))
		_, err := Signals(runID, window(), m, strings.NewReader(before+after))
		if (err == nil) != accepted {
			t.Errorf("last reading at %ds: got %v", last, err)
		}
	}
}

// With a restart sooner than the longest silence, only the readings themselves say whether the
// window was covered. A reading after the restart does not: the counters have fallen to 0 by then.
func TestShortWindow(t *testing.T) {
	w := window()
	w.To = at(60)
	for last, accepted := range map[int]bool{60: true, 0: false, 70: false} {
		m := record.Metrics{Run: record.Run{ID: runID}, Lines: []record.Metric{sample(-10, "up_total", "1"), sample(last, "up_total", "1")}}
		_, err := Signals(runID, w, m, strings.NewReader(before+after))
		if (err == nil) != accepted {
			t.Errorf("last reading at %ds: got %v", last, err)
		}
	}
}

func TestLogFromTheYearBeforeTheDelete(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 30, 0, time.UTC)
	w := Window{Change: "delete", From: start.UnixMicro(), To: start.Add(time.Minute).UnixMicro()}
	m := record.Metrics{Run: record.Run{ID: runID}, Lines: []record.Metric{
		{T: start.UnixMicro(), Name: "a_total", Value: "1"},
		{T: start.UnixMicro() + 1, Name: "a_total", Value: "1"},
	}}
	log := "I1231 23:59:00.000000 1 a.go:1] start\nW0101 00:00:40.000000 1 a.go:1] x\nI0101 00:02:00.000000 1 a.go:1] stop\n"
	set, err := Signals(runID, w, m, strings.NewReader(log))
	if err != nil || len(set) != 1 {
		t.Fatalf("got %v, %v", set, err)
	}
}

// A gauge, or a line after the restart, does not end the reading of the file.
func TestCountersBehindAGauge(t *testing.T) {
	set := find(t, metrics(sample(-20, "a", "1"), sample(10, "b_total", "1")), "")
	if !set[Signal{Kind: Metric, Name: "b_total"}] {
		t.Fatalf("got %v", set)
	}
}

func TestTimesThatGoBackBehindTheRestart(t *testing.T) {
	m := metrics()
	m.Lines = append(m.Lines, sample(1201, "a_total", "1"), sample(10, "a_total", "1"))
	_, err := Signals(runID, window(), m, strings.NewReader(before+after))
	if err == nil || !strings.Contains(err.Error(), "times go back") {
		t.Fatalf("got %v", err)
	}
}

func TestLogThatStartsAsTheDeleteDoes(t *testing.T) {
	log := header("I", 0, "1") + "a.go:1] first\n" + after
	if _, err := Signals(runID, window(), metrics(), strings.NewReader(log)); err != nil {
		t.Fatal(err)
	}
}

// klog writes no year. The 29th of February is in one of the three tried years only, and at the
// same distance from two of them the earlier one is taken.
func TestYearOfALogLine(t *testing.T) {
	day := func(year int, month time.Month, d, hour int) int64 {
		return time.Date(year, month, d, hour, 0, 0, 0, time.UTC).UnixMicro()
	}
	for _, c := range []struct {
		stamp      string
		near, want int64
	}{
		{"0229 00:00:00.000000", day(2028, time.March, 1, 0), day(2028, time.February, 29, 0)},
		{"0701 00:00:00.000000", day(2025, time.December, 30, 12), day(2025, time.July, 1, 0)},
	} {
		if got, err := logTime(c.stamp, c.near); err != nil || got != c.want {
			t.Errorf("%s: got %v, %v", c.stamp, time.UnixMicro(got).UTC(), err)
		}
	}
}
