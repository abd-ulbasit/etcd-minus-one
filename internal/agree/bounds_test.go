package agree

// The edges of the rules: a time exactly on a bound, an order of lines that the good folders do
// not have, and the words that are printed. Each was a change to the code that no other test saw.

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func observed(lines ...record.ObservationLine) record.Observation {
	return record.Observation{Lines: lines}
}

func TestTheDeleteMayBeTheFirstWrite(t *testing.T) {
	t.Parallel()
	if _, ok := ghostDelete(observed(write(record.OpDelete, "ghost", "", 39, 40))); !ok {
		t.Error("not found")
	}
}

// The delete is asked for at second 39.
func TestAnswersAskedWithTheDeleteAreNotBeforeIt(t *testing.T) {
	t.Parallel()
	failed := record.Answer{Start: at(39), End: at(39.5), How: record.HowGet, Name: "keep", Error: "timeout"}
	for name, answer := range map[string]record.Answer{
		"a request that failed": failed,
		"a wrong list":          listAt(0, 39, objects("9", "")),
	} {
		f := good(fired.Clean, "id1")
		f.add(4, answer)
		deleted, _ := ghostDelete(f.observation)
		if reason := wrongBefore(f.observation, deleted); reason != "" {
			t.Errorf("%s: got %q", name, reason)
		}
	}
}

// Line 4 is right after the OPEN at second 7. Only the watch is looked at here.
func TestEdgesOfWhatTheWatchShowedBeforeTheDelete(t *testing.T) {
	t.Parallel()
	update := func(from, to float64) record.Write { return write(record.OpUpdate, "keep", "14", from, to) }
	cases := map[string]struct {
		lines []record.ObservationLine
		wrong bool
	}{
		"a wrong event, seen with the delete": {
			[]record.ObservationLine{event(1, record.TypeModified, "keep", "99", 39)}, false},
		"a wrong event written after a later one": {[]record.ObservationLine{
			event(1, record.TypeModified, "keep", "99", 45),
			event(1, record.TypeModified, "keep", "99", 7.5)}, true},
		"a wrong event after one of another object": {[]record.ObservationLine{
			event(1, record.TypeAdded, "other", "20", 7.5),
			event(1, record.TypeModified, "keep", "99", 7.6)}, true},
		"a write that began with the OPEN is not shown": {[]record.ObservationLine{update(7, 7.2)}, false},
		"a write of another object is not shown": {
			[]record.ObservationLine{write(record.OpCreate, "other", "14", 8, 9)}, false},
		"an event seen as its write began": {[]record.ObservationLine{
			update(7.2, 7.4), event(1, record.TypeModified, "keep", "14", 7.2)}, false},
		"a write confirmed as the delete was asked for": {[]record.ObservationLine{update(38, 39)}, false},
	}
	for name, c := range cases {
		f := good(fired.Clean, "id1")
		f.add(4, c.lines...)
		deleted, _ := ghostDelete(f.observation)
		if reason := wrongEvents(f.observation, deleted); (reason != "") != c.wrong {
			t.Errorf("%s: got %q", name, reason)
		}
	}
}

func TestEdgesOfTheListWhileLate(t *testing.T) {
	t.Parallel()
	deleted := write(record.OpDelete, "ghost", "", 39, 40)
	arrives := func(t float64) record.Watch { return event(1, record.TypeDeleted, "ghost", "12", t) }
	list := func(t float64) record.Answer { return listAt(0, t, objects("10", "")) }
	cases := map[string]struct {
		lines []record.ObservationLine
		found bool
	}{
		"a list as the delete was confirmed":     {[]record.ObservationLine{arrives(42), list(40)}, true},
		"a list as the delete arrived":           {[]record.ObservationLine{arrives(42), list(42)}, false},
		"a list between the delete and its copy": {[]record.ObservationLine{arrives(41), arrives(43), list(42)}, false},
	}
	for name, c := range cases {
		if err := listedWhileLate(observed(c.lines...), deleted); (err == nil) != c.found {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestWantThatIsNull(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.want = "null"
	refused(t, f.write(t), "want.json: not an object")
}

// Without a known row there is no flag to ask about, and no second reason made of nothing.
func TestUnknownRowAsksNothingOfTheFlag(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.want = `{"row":2,"variant":"break","run":"id1"}`
	run := refused(t, f.write(t), "unknown row 2")
	if reasons := strings.Join(run.Refusals, " "); strings.Contains(reasons, "the flag") {
		t.Errorf("got %q", reasons)
	}
}

func TestHowFarFromTheDeleteIsSaid(t *testing.T) {
	t.Parallel()
	for by, said := range map[time.Duration]string{
		-time.Second - time.Microsecond:  "minus first saw it -1.000001s after the answer to it",
		5*time.Second + time.Microsecond: "minus first saw it 5.000001s after the answer to it",
	} {
		f := good(fired.Clean, "id1")
		shiftLog(f, by)
		refused(t, f.write(t), said)
	}
}

// The delete is asked for at second 39, and the restart takes from second 1241 to 1251.
func TestLogsThatJustCoverTheRestart(t *testing.T) {
	t.Parallel()
	for name, logs := range map[string][2]string{
		"log 1 from the delete to the restart": {klogAt(39, "a") + klogAt(1241, "b"), startedAt(1241)},
		"log 1 ends and log 2 begins when the server is ready": {
			klogAt(39, "a") + klogAt(1251, "b"), klogAt(1251, "started")},
	} {
		f := good(fired.Clean, "id1")
		f.log1, f.log2 = logs[0], logs[1]
		if run := Judge(f.write(t)); len(run.Refusals) > 0 {
			t.Errorf("%s: %q", name, run.Refusals)
		}
	}
}

// The delete is confirmed at second 40. The restart at second 1240 makes the run exactly 20 minutes.
func TestEdgesOfTheLength(t *testing.T) {
	t.Parallel()
	for name, cleanups := range map[string][]int64{
		"a clean-up as the delete was confirmed": {at(40), at(340)},
		"a clean-up as the restart began":        {at(940), at(1240)},
	} {
		f := &files{observation: observation(fired.Clean, "id1", 1240),
			flagB: &fired.Report{Compactions: cleanups}}
		var a Agreement
		a.checkLength(Run{files: f})
		if len(a.Refusals) > 0 {
			t.Errorf("%s: %q", name, a.Refusals)
		}
	}
}

// The folders may be given in any order.
func TestOtherVariantsBetweenTheRunsDoNotHideADifference(t *testing.T) {
	t.Parallel()
	run := func(v fired.Variant, name string) Run {
		r := Run{judged: true, files: &files{variant: v}}
		r.etcd.Name = name
		return r
	}
	a := Agreement{Runs: []Run{run(fired.Clean, "pass"), run(fired.Break, "one"), run(fired.Break, "two")}}
	a.checkSame()
	if len(a.Refusals) != 1 {
		t.Errorf("got %q", a.Refusals)
	}
}

func TestBlindRunAfterOneThatWasNotJudged(t *testing.T) {
	t.Parallel()
	blind := Run{Dir: "second", judged: true, blind: errors.New("no metrics"), files: &files{variant: fired.Break}}
	a := Agreement{Runs: []Run{{Dir: "first"}, blind}, Refusals: []string{"first: not judged"}}
	a.whoNoticed("")
	if !slices.Contains(a.Refusals, "second: who noticed: no metrics") {
		t.Errorf("got %q", a.Refusals)
	}
}

func TestWhatIsToldOfWhoNoticed(t *testing.T) {
	t.Parallel()
	const none, noAlert = "No signal was more frequent", "no alert of these rules"
	metric := noticed.Row{Signal: noticed.Signal{Kind: noticed.Metric, Name: "m_total"}, Breaks: 3}
	logged := noticed.Row{Signal: noticed.Signal{Kind: noticed.LogLine, Name: "E a.go"}, Breaks: 3}
	says := func(rows []noticed.Row, rulesDir, words string) bool {
		return strings.Contains(strings.Join(tell(rows, rulesDir, noticed.Rules{}), "\n"), words)
	}
	if !says(nil, "", none) || says([]noticed.Row{metric}, "", none) {
		t.Error("that there is no signal is said only when there is none")
	}
	if says([]noticed.Row{metric}, "", noAlert) {
		t.Error("without a folder of rules no alert is looked up")
	}
	if says([]noticed.Row{logged}, "rules", noAlert) || !says([]noticed.Row{metric}, "rules", noAlert) {
		t.Error("alerts are looked up for metrics only")
	}
}

func TestEdgesOfTheTimeline(t *testing.T) {
	t.Parallel()
	text := strings.Join(Judge(good(fired.Clean, "id1").write(t)).timeline, "\n")
	if strings.Contains(text, "all rounds are right") {
		t.Errorf("nothing was wrong, so nothing healed:\n%s", text)
	}
	failed := record.Answer{Start: at(1), End: at(2), How: record.HowGet, Name: "keep", Error: "timeout"}
	// No restart, and a request that failed before the wrong one.
	got := answerMoments(observed(failed, listAt(0, 3, objects("9", ""))))
	if !slices.ContainsFunc(got, func(m moment) bool { return m.t == at(3) }) {
		t.Errorf("the wrong list is missing: %v", got)
	}
	ready := record.Restart{Start: at(100), Ready: at(110)}
	got = answerMoments(observed(ready, listAt(0, 110, record.Objects{})))
	if !slices.Contains(got, moment{at(110), "first right list after the restart"}) {
		t.Errorf("a list asked as the server was ready counts: %v", got)
	}
}

func TestWhichCleanupsAreShown(t *testing.T) {
	t.Parallel()
	shown := func(n int) (times []int64, words string) {
		var all []int64
		for i := range n {
			all = append(all, int64(i))
		}
		for _, m := range cleanups(all) {
			times, words = append(times, m.t), words+m.what+"\n"
		}
		return times, words
	}
	if times, words := shown(maxCleanups); len(times) != 10 || strings.Contains(words, "not shown") {
		t.Errorf("all of 10 are shown: %v\n%s", times, words)
	}
	times, words := shown(11)
	if !slices.Equal(times, []int64{0, 1, 2, 3, 4, 5, 7, 8, 9, 10}) || !strings.Contains(words, "and 1 more not") {
		t.Errorf("got %v\n%s", times, words)
	}
}

// The second log is read even when the first cannot be. Only this reading looks at the first line.
func TestBothLogsOfTheServerAreLookedAt(t *testing.T) {
	t.Parallel()
	f := good(fired.Break, "id1")
	f.first2 = "text\n"
	dir := f.write(t)
	check(t, os.Remove(filepath.Join(dir, "b", "apiserver-1.log")))
	refused(t, dir, "apiserver-2.log: the first line is not")
}

var errDisk = errors.New("the disk is gone")

// brokenDisk fails every read. A reader that does not give up on that would ask for ever.
type brokenDisk struct{ reads int }

func (d *brokenDisk) Read([]byte) (int, error) {
	if d.reads++; d.reads > 100 {
		panic("a read error was not returned")
	}
	return 0, errDisk
}

// Not t.Parallel, so that it runs before the tests with cut off files: a reading that never gives
// up would hang in those, and this one ends the test run instead.
func TestReadErrorEndsTheReading(t *testing.T) {
	if err := refuseLaterRunLine(bufio.NewReader(&brokenDisk{})); !errors.Is(err, errDisk) {
		t.Errorf("got %v", err)
	}
}
