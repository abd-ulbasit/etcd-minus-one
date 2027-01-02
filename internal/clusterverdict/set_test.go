package clusterverdict

// Sets of nine. Each run is judged from a folder. A set is then the nine verdicts, as Agree hands them
// on, so that a folder is judged once and not once for every planted mistake.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// rules are alert rules that name none of the metrics of the made up runs.
const rules = "testdata/rules"

// The places of the variants among the nine.
const firstBreak, firstTwin, firstClean = 0, 3, 6

// oneOfNine is the run at place i of the nine of a row. Each begins at another time.
func oneOfNine(number, i int) *fixture {
	variant := variants[i/3]
	f := newFixture(number, variant, "r"+strconv.Itoa(number)+"-"+strconv.Itoa(i))
	f.changes[0].from += float64(i) / 1000
	f.changes[0].call += float64(i) / 1000
	return f
}

// place judges the run at place i of a row after the changes to it: plan before the files are made,
// and edit after.
func place(t testing.TB, number, i int, plan, edit func(*fixture)) Run {
	t.Helper()
	f := oneOfNine(number, i)
	if plan != nil {
		plan(f)
	}
	f.build()
	if edit != nil {
		edit(f)
	}
	dir := filepath.Join(t.TempDir(), f.id)
	f.writeTo(t, dir)
	return Judge(dir)
}

var (
	cache   = map[int][]Run{}
	caching sync.Mutex
)

// nine are the good runs of a row. The caller may replace them, and change their fields, but not what
// is in their slices.
func nine(t testing.TB, number int) []Run {
	t.Helper()
	caching.Lock()
	defer caching.Unlock()
	if cache[number] == nil {
		for i := range allRuns {
			cache[number] = append(cache[number], place(t, number, i, nil, nil))
		}
	}
	return slices.Clone(cache[number])
}

// rowRefused wants the row refused with each of the words in a reason, and nothing said of who noticed.
func rowRefused(t *testing.T, name string, row Row, words ...string) {
	t.Helper()
	if row.Accepted || len(row.Signals) != 0 || len(row.Alerts.Rows)+len(row.Alerts.After) != 0 {
		t.Errorf("%s: accepted %v, %+v", name, row.Accepted, row.Signals)
	}
	all := strings.Join(row.Refusals, "\n")
	for _, w := range words {
		if !strings.Contains(all, w) {
			t.Errorf("%s: want %q, got %q", name, w, row.Refusals)
		}
	}
}

// only wants one reason, with these words.
func only(t *testing.T, name string, row Row, words ...string) {
	t.Helper()
	rowRefused(t, name, row, words...)
	if len(row.Refusals) != 1 {
		t.Errorf("%s: want one reason, got %q", name, row.Refusals)
	}
}

func TestAGoodSetOfEachRow(t *testing.T) {
	t.Parallel()
	for _, cluster := range rows.Cluster() {
		var dirs []string
		for i := range allRuns {
			f := oneOfNine(cluster.Number, i)
			f.build()
			dirs = append(dirs, filepath.Join(t.TempDir(), f.id))
			f.writeTo(t, dirs[i])
		}
		row := Agree(cluster.Number, dirs, rules)
		if !row.Accepted || len(row.Refusals) != 0 || len(row.Runs) != 9 || len(row.Disagreements) != 0 ||
			row.Commit != commit || row.Kubernetes != "v1.37.0" || row.Etcd != "3.6.0" {
			t.Fatalf("row %d: %q, %+v", cluster.Number, row.Refusals, row.Disagreements)
		}
		wantSignals := []SignalCount{
			{Signal: Signal{"log", "W server.go:#] cache does not match", ""}, Runs: Counts{Breaks: 3}, Noticed: true},
			{Signal: Signal{"metric", "mismatch_total", ""}, Runs: Counts{Breaks: 3}, Noticed: true}}
		stuck := noticed.AlertRow{Name: "KubeStuck", Runs: noticed.PerVariant{3}, Answered: threeEach}
		later := stuck
		later.Later = true
		wantAlerts := noticed.AlertReport{Answered: threeEach, HeardAfter: threeEach,
			Rows: []noticed.AlertRow{stuck}, After: []noticed.AlertRow{later}}
		if !reflect.DeepEqual(row.Signals, wantSignals) || !reflect.DeepEqual(row.Alerts, wantAlerts) {
			t.Errorf("row %d: %+v, %+v", cluster.Number, row.Signals, row.Alerts)
		}
		for _, run := range row.Runs {
			if run.Signals != nil {
				t.Errorf("row %d: the signals of %s are in the file of the row", cluster.Number, run.Dir)
			}
		}
		// A table reads the file: nothing is lost on the way.
		data, err := json.Marshal(row)
		check(t, err)
		var back Row
		check(t, json.Unmarshal(data, &back))
		again, err := json.Marshal(back)
		check(t, err)
		if string(again) != string(data) || len(back.Runs[0].Steps) != 3 || len(back.Runs[0].Watches) == 0 {
			t.Errorf("row %d does not come back from JSON", cluster.Number)
		}
	}
}

// named gives a fixture another run ID.
func named(id string) func(*fixture) {
	return func(f *fixture) {
		f.want = strings.Replace(f.want, f.id, id, 1)
		f.id = id
	}
}

func TestNineFolders(t *testing.T) {
	t.Parallel()
	good := nine(t, 1)
	rowRefused(t, "eight", combine(1, good[:8], rules), "a row has nine folders: found 8, want 9",
		"three runs of each variant: found 2 clean runs, want 3")
	rowRefused(t, "none", combine(1, nil, rules), "found 0, want 9")
	ten := append(slices.Clone(good), place(t, 1, firstClean, named("more"), nil))
	rowRefused(t, "ten", combine(1, ten, rules), "found 10, want 9", "found 4 clean runs, want 3")
	four := slices.Clone(good)
	four[firstTwin] = place(t, 1, firstBreak, func(f *fixture) {
		named("fourth")(f)
		f.changes[0].from, f.changes[0].to = f.changes[0].from+0.2, f.changes[0].to+0.2
		f.changes[0].call, f.changes[0].made = f.changes[0].call+0.2, f.changes[0].made+0.2
	}, nil)
	rowRefused(t, "four breaks", combine(1, four, rules), "found 4 break runs, want 3", "found 2 twin runs, want 3")
	if len(combine(1, four, rules).Refusals) != 2 {
		t.Error(combine(1, four, rules).Refusals)
	}
}

func TestTheRowThatIsAskedFor(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstTwin] = place(t, 4, firstTwin, nil, nil)
	only(t, "a folder of row 4", combine(1, set, rules), set[firstTwin].Dir+
		": rule: every folder is of the row asked for: found row 4, want row 1")
	rowRefused(t, "row 2", combine(2, nine(t, 1), rules), "a row of a cluster is asked for", "found row 1, want row 2")
}

func TestAFolderOfMilestone2(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstTwin] = Judge("../table/testdata/row1/twin-row1-3")
	rowRefused(t, "milestone 2", combine(1, set, rules),
		`twin-row1-3: want.json: rule: a cluster run says "cluster": true, found ""`,
		"b/cluster.jsonl: the file is missing")
}

func TestOneRunTwice(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	// The folder has to be there still, and those of nine are gone with the test that made them.
	f := oneOfNine(1, firstTwin)
	f.build()
	dir, copied := filepath.Join(t.TempDir(), f.id), filepath.Join(t.TempDir(), "copy")
	f.writeTo(t, dir)
	// The same folder under another name.
	check(t, os.CopyFS(copied, os.DirFS(dir)))
	set[firstTwin], set[firstTwin+1] = Judge(dir), Judge(copied)
	rowRefused(t, "one folder twice", combine(1, set, rules),
		"r1-3 and copy: rule: nine runs have nine IDs",
		"r1-3 and copy: rule: no two runs send their first request at the same time")

	// The two may stand anywhere among the nine.
	for _, other := range []int{firstTwin + 1, firstClean + 2} {
		set = nine(t, 1)
		set[other].ID = set[firstTwin].ID
		only(t, "one ID", combine(1, set, rules), `nine runs have nine IDs: both have "r1-3"`)
		set = nine(t, 1)
		set[other].FirstRequest = set[firstTwin].FirstRequest
		only(t, "one time", combine(1, set, rules), "no two runs send their first request at the same time")
	}
}

// editCommits changes the commit of every file of a run.
func editCommits(run *Run, commit string) {
	run.Commits = slices.Clone(run.Commits)
	for i := range run.Commits {
		run.Commits[i].Commit = commit
	}
}

func TestOneKnownCommit(t *testing.T) {
	t.Parallel()
	other := place(t, 1, firstClean, nil, func(f *fixture) {
		f.logA.Run.Commit, f.logB.Run.Commit, f.metrics.Run.Commit, f.alerts.Run.Commit = "c2", "c2", "c2", "c2"
	})
	set := nine(t, 1)
	set[firstClean] = other
	only(t, "two commits", combine(1, set, rules), `one commit in every file of every run: found ["`+commit+`" "c2"]`)
	for _, bad := range []string{"unknown", commit + "-modified"} {
		set = nine(t, 1)
		for i := range set {
			editCommits(&set[i], bad)
		}
		row := combine(1, set, rules)
		rowRefused(t, bad, row, `rule: a known commit without changes: a/minus.jsonl was built from "`+bad+`"`)
		if len(row.Refusals) != 9*len(set[0].Commits) {
			t.Error(row.Refusals)
		}
	}
	set = nine(t, 1)
	for i := range set {
		set[i].Commits = nil
	}
	only(t, "no commit", combine(1, set, rules), "found [], want one")
}

// short is the plan of a quick run: about 4 minutes for each step, between two rounds.
func short(f *fixture) {
	f.times = times{260, 320, 560, 570, 810}
}

// A run that is too short to count is accepted by itself, so that it can be tried out. Among nine it is
// refused for its length and its clean-ups, and for nothing else.
func TestAFourMinuteRunAmongNine(t *testing.T) {
	t.Parallel()
	for _, cluster := range rows.Cluster() {
		quick := place(t, cluster.Number, firstTwin, short, nil)
		if !quick.Accepted {
			t.Fatalf("row %d: %q", cluster.Number, quick.Refusals)
		}
		set := nine(t, cluster.Number)
		set[firstTwin] = quick
		row := combine(cluster.Number, set, rules)
		first := time.Duration(quick.Restarts[0].Start-quick.LastStart) * time.Microsecond
		rowRefused(t, "a quick run", row,
			quick.Dir+": rule: long enough from the last request or outage to the restart of the API server: "+
				"found "+first.String()+", want 20m0s or more",
			"long enough after the restart of the API server, until that of the kubelet: found 4m0s, want 5m0s or more",
			"long enough after the restart of the kubelet, until the last round ends: found 4m0s, want 5m0s or more",
			"history clean-ups between the last request or outage and the restart of the API server: found 0")
		if len(row.Refusals) != 4 {
			t.Errorf("row %d: %q", cluster.Number, row.Refusals)
		}
	}
}

func TestRow7CountsFromTheEndOfTheSecondOutage(t *testing.T) {
	t.Parallel()
	for _, i := range []int{firstBreak, firstTwin} {
		// 20 minutes and a second after the last request, which is 19 minutes and 34 seconds after
		// the second outage.
		run := place(t, 7, i, func(f *fixture) {
			f.times = times{15.11 + 1201, 15.11 + 1261, 15.11 + 1571, 15.11 + 1591, 15.11 + 1901}
		}, nil)
		set := nine(t, 7)
		set[i] = run
		only(t, "row 7", combine(7, set, rules), "to the restart of the API server: found 19m34.11s, want 20m0s")
	}
}

func TestTheLengthsExactly(t *testing.T) {
	t.Parallel()
	us := int64(1)
	for name, c := range map[string]struct {
		edit func(*Run, int64)
		want time.Duration
	}{
		"first step":  {func(r *Run, d int64) { r.LastStart = r.Restarts[0].Start - d }, 20 * time.Minute},
		"second step": {func(r *Run, d int64) { r.Restarts[0].Ready = r.Restarts[1].Start - d }, 5 * time.Minute},
		"third step":  {func(r *Run, d int64) { r.End = r.Restarts[1].Ready + d }, 5 * time.Minute},
	} {
		for less, accepted := range map[int64]bool{0: true, us: false} {
			set := nine(t, 1)
			set[0].Restarts = slices.Clone(set[0].Restarts)
			c.edit(&set[0], c.want.Microseconds()-less)
			if row := combine(1, set, rules); row.Accepted != accepted {
				t.Errorf("%s, %d short: %q", name, less, row.Refusals)
			}
		}
	}
}

func TestBothRestartsInTheirOrder(t *testing.T) {
	t.Parallel()
	api := Restart{What: record.StepAPIServer}
	kubelet := Restart{What: record.StepKubelet}
	for name, restarts := range map[string][]Restart{"none": nil, "one": {api}, "other": {kubelet, api},
		"three": {api, kubelet, kubelet}, "the API server twice": {api, api}, "the kubelet twice": {kubelet, kubelet}} {
		set := nine(t, 1)
		set[0].Restarts = restarts
		only(t, name, combine(1, set, rules), "rule: the API server and then the kubelet are restarted: found")
	}
	set := nine(t, 1)
	set[0] = place(t, 1, 0, nil, func(f *fixture) {
		n := len(f.cluster)
		a, k := f.cluster[n-2].(record.Step), f.cluster[n-1].(record.Step)
		a.What, k.What = k.What, a.What
		f.cluster[n-2], f.cluster[n-1] = a, k
	})
	rowRefused(t, "kubelet first", combine(1, set, rules), `found ["kubelet" "apiserver"], want ["apiserver" "kubelet"]`)
}

func TestCleanUpsAboutFiveMinutesApart(t *testing.T) {
	t.Parallel()
	good := nine(t, 1)
	from, restart := good[0].LastStart, good[0].Restarts[0].Start
	minutes := func(m float64) int64 { return from + int64(m*60e6) }
	for name, c := range map[string]struct {
		calls    []int64
		accepted bool
	}{
		"5 minutes":         {[]int64{minutes(1), minutes(6)}, true},
		"after a lost one":  {[]int64{minutes(1), minutes(11)}, false},
		"too close":         {[]int64{minutes(1), minutes(2)}, false},
		"one":               {[]int64{minutes(1)}, false},
		"before the start":  {[]int64{from - 1, from - 1 + 300e6}, false},
		"after the restart": {[]int64{restart + 1 - 300e6, restart + 1}, false},
		"at both ends":      {[]int64{restart - 300e6, restart}, true},
	} {
		set := nine(t, 1)
		set[0].Cleanups = c.calls
		row := combine(1, set, rules)
		if row.Accepted != c.accepted {
			t.Errorf("%s: %q", name, row.Refusals)
		}
		if !c.accepted {
			only(t, name, row, "history clean-ups")
		}
	}
}

// A refusal of one run refuses the row, and so would a run that is not accepted and says nothing.
func TestARefusedRunRefusesTheRow(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstTwin] = place(t, 1, firstTwin, nil, func(f *fixture) { f.editRound(2, wrong[5]) })
	only(t, "a twin with one no", combine(1, set, rules), "a twin run answers yes", "step 2, question 5: found no")
	set = nine(t, 1)
	set[firstBreak] = place(t, 1, firstBreak, nil, func(f *fixture) { f.editRound(3, noReading) })
	rowRefused(t, "a break with a hole", combine(1, set, rules), "step 3, question 1: found cannot judge")
	set = nine(t, 1)
	set[0].Accepted = false
	only(t, "not accepted", combine(1, set, rules), "every run is accepted: this one is not")
}

// Whichever of the three breaks has another answer, and wherever the breaks stand among the nine.
func TestBreaksThatDoNotAgreeAreMarked(t *testing.T) {
	t.Parallel()
	for other := range 3 {
		for step := 1; step <= 3; step++ {
			for _, q := range []int{1, 5, 6} {
				name := fmt.Sprintf("break %d, step %d, question %d", other+1, step, q)
				set := nine(t, 1)
				set[other] = place(t, 1, other, nil, func(f *fixture) { f.editRound(step, wrong[q]) })
				slices.Reverse(set)
				row := combine(1, set, rules)
				slices.Reverse(row.Runs)
				if !row.Accepted || !slices.Equal(row.Disagreements, []Disagreement{{step, q}}) {
					t.Errorf("%s: %q, %+v", name, row.Refusals, row.Disagreements)
				}
				at := slices.Index([]int{1, 5, 6}, q)
				if row.Runs[other].Steps[step-1].questions()[at].answer.Verdict != No ||
					row.Runs[(other+1)%3].Steps[step-1].questions()[at].answer.Verdict != Yes {
					t.Errorf("%s: the runs are not one by one", name)
				}
			}
		}
	}
}

// Another time with the same answers is no disagreement.
func TestTheSameAnswersAgree(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[1].Steps = slices.Clone(set[1].Steps)
	set[1].Steps[0].RightFrom += 60_000_000
	set[1].Steps[1].Confirmed.Reason = "another reason"
	// Twins and clean runs are not compared.
	set[firstTwin].Steps = slices.Clone(set[firstTwin].Steps)
	set[firstTwin].Steps[0].Runs.Verdict = No
	if row := combine(1, set, rules); len(row.Disagreements) != 0 {
		t.Errorf("%+v", row.Disagreements)
	}
	set = nine(t, 1)
	set[0].Steps = nil // a break that was not judged has no answer to hold against the others
	set[0].Accepted, set[0].Refusals = false, []string{"x"}
	if row := combine(1, set, rules); len(row.Disagreements) != 0 {
		t.Errorf("%+v", row.Disagreements)
	}
}

// fired is an alert of a row: in how many runs that could tell it fired, and how many could.
func firedRow(name string, fired, answered noticed.PerVariant) noticed.AlertRow {
	return noticed.AlertRow{Name: name, Runs: fired, Answered: answered}
}

var threeEach = noticed.PerVariant{3, 3, 3}

// The issue's case: an alert that fired in a twin which has a gap. The row must say so, and not
// that no twin had it. Package noticed counts, and this is what comes of it from the folders.
func TestAnAlertInATwinWithAGap(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstTwin] = place(t, 1, firstTwin, nil, func(f *fixture) {
		f.alerts.Lines[3].Data = false
		f.alerts.Lines[4].Alerts = append(slices.Clone(f.alerts.Lines[4].Alerts),
			record.Alert{Name: "KubeStuck", State: record.AlertFiring, Object: "web"})
	})
	if got := set[firstTwin].Alerts; got.Answered || !strings.Contains(got.Why, "data is false") || got.Fired != nil ||
		!slices.Equal(got.Unanswered, []string{"KubeStuck"}) {
		t.Errorf("the run: %+v", got)
	}
	row := combine(1, set, rules)
	want := firedRow("KubeStuck", noticed.PerVariant{3}, noticed.PerVariant{3, 2, 3})
	want.Unanswered = noticed.PerVariant{0, 1, 0}
	if !row.Accepted || !slices.Equal(row.Alerts.Rows, []noticed.AlertRow{want}) || row.Alerts.Rows[0].Noticed() ||
		!strings.Contains(row.Alerts.Who(), "no answer about alerts: 8 of 9") {
		t.Errorf("%q, %+v, %s", row.Refusals, row.Alerts, row.Alerts.Who())
	}
}

// Readings that stop soon after the restart are not "nothing fired after it", whether they say that
// they have no data or are not there at all. The result says which.
func TestAlertsThatStopAfterTheRestart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		why  string
		edit func(*fixture)
	}{
		"without data": {"data is false", func(f *fixture) {
			for i, reading := range f.alerts.Lines {
				if reading.T > at(f.times.apiStart+60) {
					f.alerts.Lines[i].Data, f.alerts.Lines[i].Alerts = false, record.AlertList{}
				}
			}
		}},
		"not there": {"no reading for more than", func(f *fixture) {
			f.alerts.Lines = slices.DeleteFunc(f.alerts.Lines, func(r record.Reading) bool {
				return r.T > at(f.times.apiStart+90)
			})
		}},
	} {
		run := place(t, 1, firstTwin, nil, c.edit)
		got := run.Alerts
		if !run.Accepted || !got.Answered || !got.LaterGap || !strings.Contains(got.LaterWhy, c.why) {
			t.Fatalf("%s: %q, %+v", name, run.Refusals, got)
		}
		set := nine(t, 1)
		set[firstTwin] = run
		report := combine(1, set, rules).Alerts
		if report.HeardAfter != (noticed.PerVariant{3, 2, 3}) ||
			!strings.Contains(report.AfterRestart(), "what is not listed is not known") {
			t.Errorf("%s: %v, %s", name, report.HeardAfter, report.AfterRestart())
		}
	}
	good := nine(t, 1)
	if got := good[firstTwin].Alerts; got.LaterGap || got.LaterWhy != "" {
		t.Errorf("a good run: %+v", got)
	}
	if got := combine(1, good, rules).Alerts.AfterRestart(); strings.Contains(got, "not known") {
		t.Error(got)
	}
}

// Every field of what a run heard reaches the comparison.
func TestWhatARunHeardIsCompared(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstClean].heard.Alerts = noticed.Heard{Answered: true, Fired: alertSet("Once"), Unanswered: alertSet("Blind"),
		Later: alertSet("Late"), Pending: alertSet("Slow"), HeardLater: true, LaterGap: true}
	row := combine(1, set, rules)
	blind := firedRow("Blind", noticed.PerVariant{}, threeEach)
	blind.Unanswered = noticed.PerVariant{0, 0, 1}
	slow := firedRow("Slow", noticed.PerVariant{0, 0, 1}, threeEach)
	slow.Pending = true
	want := noticed.AlertReport{Answered: threeEach, HeardAfter: noticed.PerVariant{3, 3, 2},
		Pending: []noticed.AlertRow{slow},
		Rows: []noticed.AlertRow{blind, firedRow("KubeStuck", noticed.PerVariant{3}, threeEach),
			firedRow("Once", noticed.PerVariant{0, 0, 1}, threeEach)},
		After: []noticed.AlertRow{
			{Name: "KubeStuck", Later: true, Runs: noticed.PerVariant{3}, Answered: noticed.PerVariant{3, 3, 2}},
			{Name: "Late", Later: true, Answered: noticed.PerVariant{3, 3, 2}, Unanswered: noticed.PerVariant{0, 0, 1}}}}
	if !row.Accepted || !reflect.DeepEqual(row.Alerts, want) {
		t.Errorf("%q\n got %+v\nwant %+v", row.Refusals, row.Alerts, want)
	}
}

// rulesFolder is a folder with this many rules that name no metric of a run, and then these.
func rulesFolder(t *testing.T, many int, more ...string) string {
	t.Helper()
	var text strings.Builder
	for i := range many {
		fmt.Fprintf(&text, "- alert: Other%d\n  expr: other_total > 0\n", i)
	}
	dir := t.TempDir()
	check(t, os.WriteFile(filepath.Join(dir, "rules.yaml"), []byte(text.String()+strings.Join(more, "")), 0o600))
	return dir
}

const (
	mismatch = "- alert: Mismatch\n  expr: mismatch_total > 0\n"
	// The alert of the chart that a row asks for by its name: it reads a counter of the API server.
	terminated = "- alert: KubeAPITerminatedRequests\n  expr: terminated_total > 0\n"
)

// A folder like the chart has 140 names of alerts, the one of the API server among them.
func TestTheAlertRules(t *testing.T) {
	t.Parallel()
	row := combine(1, nine(t, 1), rulesFolder(t, 138, mismatch, terminated))
	if !row.Accepted || row.AlertNames != 140 || len(row.Signals) != 2 ||
		!slices.Equal(row.Signals[1].Alerts, []string{"Mismatch"}) || row.Signals[0].Alerts != nil {
		t.Errorf("%q, %d names, %+v", row.Refusals, row.AlertNames, row.Signals)
	}
	for name, none := range map[string]string{"an empty folder": t.TempDir(), "no folder": ""} {
		only(t, name, combine(1, nine(t, 1), none), "rule: the alert rules can be read")
	}
}

// With part of the chart, "no alert names this metric" would be said where nobody looked.
func TestOnlyAPartOfTheChart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		dir  string
		read string
	}{
		"one":       {rulesFolder(t, 0, mismatch), "read 1 names, without"},
		"one short": {rulesFolder(t, 137, mismatch, terminated), "read 139 names, with"},
		// The chart has more rules than names: a name counts once.
		"one short and one twice": {rulesFolder(t, 137, mismatch, mismatch, terminated), "read 139 names, with"},
		"one short and one that is commented out": {rulesFolder(t, 138, terminated, "# - alert: Off\n"),
			"read 139 names, with"},
		"all but the one of the API server": {rulesFolder(t, 139, mismatch), "read 140 names, without"},
		// What the Prometheus of a cluster loads reads no counter of the API server.
		"lab/cluster": {"../../lab/cluster", "read 36 names, without"},
	} {
		row := combine(1, nine(t, 1), c.dir)
		only(t, name, row, "rule: who noticed is said with all the alert rules of the pinned chart: 140 names or "+
			"more, KubeAPITerminatedRequests among them. Give -rules the folder that lab/fetch.sh rules makes, "+
			"not lab/cluster: "+c.read+" KubeAPITerminatedRequests")
		if !strings.Contains(c.read, fmt.Sprintf("read %d ", row.AlertNames)) {
			t.Errorf("%s: the row says %d", name, row.AlertNames)
		}
	}
	// A rule in a folder below counts too, and a recording rule does not.
	dir := rulesFolder(t, 138, terminated, "- record: a:b\n  expr: 1\n")
	check(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o700))
	check(t, os.WriteFile(filepath.Join(dir, "sub", "more.yaml"), []byte("  "+mismatch), 0o600))
	if row := combine(1, nine(t, 1), dir); !row.Accepted || row.AlertNames != 140 {
		t.Errorf("%q, %d names", row.Refusals, row.AlertNames)
	}
}

// The numbers are those of the chart that lab/fetch.sh pins. A new chart has to be counted again.
func TestTheNamesOfThePinnedChart(t *testing.T) {
	fetch, err := os.ReadFile("../../lab/fetch.sh")
	check(t, err)
	const chart = "kube-prometheus-stack-96.9.4"
	if !strings.Contains(string(fetch), "chart="+chart+"\n") {
		t.Fatalf("lab/fetch.sh pins another chart than %s: count its alerts again", chart)
	}
	dir := "../../.lab/" + chart
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		t.Skip("the chart is not here: lab/fetch.sh rules")
	}
	names, err := readAlertNames(dir)
	if err != nil || len(names) != chartAlerts || !names[apiServerAlert] {
		t.Errorf("%d names, %s among them: %v, and %v", len(names), apiServerAlert, names[apiServerAlert], err)
	}
}

func TestOneVersionInAllNine(t *testing.T) {
	t.Parallel()
	for what, edit := range map[string]func(*Run, string){
		"Kubernetes": func(r *Run, v string) { r.Kubernetes = v },
		"etcd":       func(r *Run, v string) { r.Etcd = v },
	} {
		for other, found := range map[string]string{"v9": ` "v9"]`, "": `["" `} {
			set := nine(t, 1)
			edit(&set[firstClean], other)
			only(t, what+" "+other, combine(1, set, rules), "rule: one version of "+what+" in all nine runs: found ",
				found)
		}
		set := nine(t, 1)
		for i := range set {
			edit(&set[i], "")
		}
		only(t, "no "+what, combine(1, set, rules), "rule: one version of "+what+` in all nine runs: found [""]`)
	}
}

// alertSet is what package noticed gives for alerts of these names.
func alertSet(names ...string) noticed.Set {
	set := noticed.Set{}
	for _, name := range names {
		set[noticed.Signal{Kind: noticed.AlertSignal, Name: name}] = true
	}
	return set
}

// An alert that waits longer than a run looks is pending at the restart. The file of the row lists it
// apart, marked, so that no table takes it for one that fired.
func TestAPendingAlertReachesTheFileOfTheRow(t *testing.T) {
	t.Parallel()
	set := nine(t, 1)
	set[firstBreak] = place(t, 1, firstBreak, nil, func(f *fixture) {
		last := 0
		for i, reading := range f.alerts.Lines {
			if reading.T <= at(f.times.apiStart) {
				last = i
			}
		}
		f.alerts.Lines[last].Alerts = append(slices.Clone(f.alerts.Lines[last].Alerts),
			record.Alert{Name: "KubeSlow", State: record.AlertPending, Object: "web"})
	})
	if got := set[firstBreak].Alerts; !slices.Equal(got.Pending, []string{"KubeSlow"}) ||
		slices.Contains(got.Fired, "KubeSlow") {
		t.Fatalf("the run: %+v", got)
	}
	data, err := json.Marshal(combine(1, set, rules))
	check(t, err)
	var row Row
	check(t, json.Unmarshal(data, &row))
	want := firedRow("KubeSlow", noticed.PerVariant{1}, threeEach)
	want.Pending = true
	if !row.Accepted || !slices.Equal(row.Alerts.Pending, []noticed.AlertRow{want}) {
		t.Errorf("%q, pending %+v", row.Refusals, row.Alerts.Pending)
	}
	for _, fired := range append(slices.Clone(row.Alerts.Rows), row.Alerts.After...) {
		if fired.Name == "KubeSlow" || fired.Pending {
			t.Errorf("listed as fired: %+v", fired)
		}
	}
}
