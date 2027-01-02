package table

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// sectionOf is the text of one row.
func sectionOf(t *testing.T, text, row string) string {
	t.Helper()
	_, after, found := strings.Cut(text, "\n## Row "+row+" in a cluster:")
	if !found {
		t.Fatalf("no section of row %s", row)
	}
	section, _, _ := strings.Cut(after, "\n## Row ")
	return "## Row " + row + " in a cluster:" + section
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// same says where two texts first differ.
func same(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(g), len(w)) {
		if i >= len(g) || i >= len(w) || g[i] != w[i] {
			t.Fatalf("line %d:\ngot  %q\nwant %q", i+1, g[min(i, len(g)-1)], w[min(i, len(w)-1)])
		}
	}
}

func TestTheTopOfTheSecondTable(t *testing.T) {
	text, err := tableOf(t, eventful())
	if err != nil {
		t.Fatal(err)
	}
	top, _, _ := strings.Cut(text, "\n## Row ")
	same(t, top, read(t, "testdata/cluster-top.md"))
}

// Row 1 in full: every run, every step, and who noticed.
func TestTheSectionOfARow(t *testing.T) {
	text, err := tableOf(t, eventful())
	if err != nil {
		t.Fatal(err)
	}
	same(t, sectionOf(t, text, "1"), read(t, "testdata/cluster-row1.md"))
}

func TestWhatTheOtherRowsSay(t *testing.T) {
	text, err := tableOf(t, eventful())
	if err != nil {
		t.Fatal(err)
	}
	for row, want := range map[string][]string{
		"4": {"A twin answered no, so what the breaks show here does not count as an effect of the broken promise. " +
			"The runs were not compared, and the row says nothing about who noticed. The reasons of " +
			"`verdict agree`:\n\n~~~text\nrun4: b: invented reason of a twin\n~~~\n",
			"| twin 2 | 2 | yes | yes | no |", "| Step |"},
		"5": {"The breaks disagree in step 3, question 5: break 1 yes, break 2 no, break 3 yes.\n",
			"| break 2 | 3 | yes | no | yes |",
			"At most 17 of them can fire in this row before that restart."},
		"7": {"Who noticed: no answer about alerts: 8 of 9 runs gave one (breaks 3 of 3, " +
			"twins 2 of 3, clean runs 3 of 3).\n",
			"Alerts after a restart: 8 of 9 runs had data there (breaks 3 of 3, twins 3 of 3, clean runs 2 of 3); " +
				"what is not listed is not known.\n",
			"Alerts that fired before the restart of the API server: none was seen, but not every run had data.\n",
			"Pending in the last reading before the restart of the API server (pending is not fired): none was seen, " +
				"but not every run had data.\n",
			"Alerts that fired after a restart: none was seen, but not every run had data.\n",
			"| no rollout | keep: Running, runs on the node | none |",
			"No counter and no log line was in more of the breaks than of the twins and than of the clean runs.\n"},
	} {
		section := sectionOf(t, text, row)
		for _, w := range want {
			if !strings.Contains(section, w) {
				t.Errorf("row %s: no %q in\n%s", row, w, section)
			}
		}
	}
	if four := sectionOf(t, text, "4"); strings.Contains(four, "Who noticed") || strings.Contains(four, "At most") {
		t.Errorf("a refused row says who noticed:\n%s", four)
	}
}

func TestTheRowsThatStopTheTable(t *testing.T) {
	change := func(number int, edit func(*clusterverdict.Row)) map[int]clusterverdict.Row {
		made := eventful()
		row := made[number]
		edit(&row)
		made[number] = row
		return made
	}
	const refused = "verdict agree refuses these runs for more than a twin that answered no"
	for name, c := range map[string]struct {
		made map[int]clusterverdict.Row
		want string
	}{
		"another reason beside the twin": {change(4, func(r *clusterverdict.Row) {
			r.Refusals = append(slices.Clone(r.Refusals), "rule: invented")
		}), "row 4: " + refused + ", 2 reasons"},
		"a twin with a reason more than its noes": {change(4, func(r *clusterverdict.Row) {
			r.Runs[4].Refusals = []string{"one", "two"}
			r.Refusals = []string{"one", "two"}
		}), refused},
		"a twin that can not be judged": {change(4, func(r *clusterverdict.Row) {
			r.Runs[4].Steps[0].Runs.Verdict = clusterverdict.CannotJudge
		}), refused},
		"a twin without its steps": {change(4, func(r *clusterverdict.Row) {
			r.Runs[4].Steps = r.Runs[4].Steps[1:2]
		}), refused},
		"a twin refused with every answer yes": {change(4, func(r *clusterverdict.Row) {
			r.Runs[4].Steps[1].Agrees = yesAnswer
		}), refused},
		"a clean run answered no": {change(7, func(r *clusterverdict.Row) {
			r.Runs[6].Steps[0].Runs, r.Runs[6].Accepted, r.Runs[6].Refusals = noAnswer, false, []string{"no"}
			r.Accepted, r.Refusals = false, []string{"no"}
		}), "row 7: " + refused},
		"a row refused without a reason": {change(7, func(r *clusterverdict.Row) { r.Accepted = false }), refused},
		"another commit":                 {change(5, func(r *clusterverdict.Row) { r.Commit = "other" }), "rows 1 and 5: want one commit"},
		"another Kubernetes":             {change(5, func(r *clusterverdict.Row) { r.Kubernetes = "v9" }), "want one commit"},
		"another etcd":                   {change(7, func(r *clusterverdict.Row) { r.Etcd = "9.9.9" }), "rows 1 and 7: want one commit"},
		"one ID in two rows": {change(5, func(r *clusterverdict.Row) { r.Runs[0].ID = "r1-break-1" }),
			`rows 1 and 5 both have a run with ID "r1-break-1"`},
		"one run in two rows": {change(5, func(r *clusterverdict.Row) { r.Runs[0].FirstRequest = 1001 }),
			"rows 1 and 5 each have a run with the same first request"},
	} {
		text, err := tableOf(t, c.made)
		if text != "" || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v and %d bytes", name, c.want, err, len(text))
		}
	}
}

func TestTheFoldersOfTheSecondTable(t *testing.T) {
	made := eventful()
	good := runDirs(t, made)
	for name, c := range map[string]struct {
		dirs []string
		want string
	}{
		"a run is missing": {good[1:], "row 1 has 8 runs, want 9"},
		"a folder of one API server": {append(runDirs(t, made), wantFolder(t, `{"row": 1, "variant": "clean", "run": "x"}`)),
			"want.json names no row of a cluster"},
		"a folder of no row": {append(runDirs(t, made), wantFolder(t, `{"row": 2, "cluster": true}`)),
			"want.json names no row of a cluster"},
	} {
		_, err := clusterTable(c.dirs, loadedRules, func(n int, _ []string) clusterverdict.Row { return made[n] })
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", name, c.want, err)
		}
	}
	if _, err := Cluster(nil, "", "no-such-file"); err == nil || !strings.Contains(err.Error(), "the cluster loads") {
		t.Errorf("no file of loaded rules: %v", err)
	}
	if _, err := Cluster(nil, "", loadedRules); err == nil || !strings.Contains(err.Error(), "row 7 has 0 runs") {
		t.Errorf("no folders: %v", err)
	}
}

// Every folder that is of no row is named, not only the first.
func TestEveryFolderOfNoRowIsNamed(t *testing.T) {
	first, second := wantFolder(t, `{"row": 2, "cluster": true}`), wantFolder(t, `{"row": 3, "cluster": true}`)
	_, err := Cluster([]string{first, second}, "", loadedRules)
	if err == nil || !strings.Contains(err.Error(), first+": want.json") || !strings.Contains(err.Error(), second+": want.json") {
		t.Errorf("got %v", err)
	}
}

// "None" says that every run had data. With a row in it, a list is shown, whatever the other runs had.
func TestAListOfAlertsWithAndWithoutData(t *testing.T) {
	all, some := noticed.PerVariant{3, 3, 3}, noticed.PerVariant{3, 2, 3}
	one := []noticed.AlertRow{{Name: "Made", Runs: noticed.PerVariant{1, 0, 0}, Answered: some}}
	for want, got := range map[string]string{
		"\nH: none.\n": listed("H", nil, all),
		"\nH: none was seen, but not every run had data.\n": listed("H", nil, some),
		"\nH:\n\n" + block([]string{one[0].String()}):       listed("H", one, some),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Cluster asks the judge of the runs. Folders with nothing but want.json are refused by it.
func TestTheSecondTableAsksTheJudge(t *testing.T) {
	text, err := Cluster(runDirs(t, eventful()), "no-such-rules", loadedRules)
	if text != "" || err == nil || !strings.Contains(err.Error(), "row 1: verdict agree refuses") {
		t.Errorf("got %v", err)
	}
}

func TestTheWorkloadsHoldTheObjectsOfTheRows(t *testing.T) {
	for _, row := range rows.Cluster() {
		if !strings.Contains(workloads[row.Number], " "+row.Object.Name+" ") || promises[row.Number] == "" {
			t.Errorf("row %d: %q", row.Number, workloads[row.Number])
		}
	}
	if len(workloads) != len(rows.Cluster()) {
		t.Errorf("%d workloads", len(workloads))
	}
}

// The time of a step leaves out the set-up before the change and our own restarts, and below 10 seconds
// it is not told in seconds.
func TestTheTimeFromWhichEveryAnswerWasRight(t *testing.T) {
	run := madeRun(1, "clean", 1)
	for step, from := range map[int]int64{1: run.LastStart, 2: run.Restarts[0].Ready, 3: run.Restarts[1].Ready} {
		for after, want := range map[int64]string{-60 * second: rightSoon, 0: rightSoon, 10*second - 1: rightSoon,
			10 * second: "after 10s", 10*second + 499_999: "after 10s", 59 * second: "after 59s"} {
			got := rightFrom(run, clusterverdict.Step{Number: step, From: 1, RightFrom: from + after})
			if got != want {
				t.Errorf("step %d, %d microseconds: got %q, want %q", step, after, got, want)
			}
		}
	}
	if got := rightFrom(run, clusterverdict.Step{Number: 1}); got != "not to the end of the step" {
		t.Errorf("never right: %q", got)
	}
}

func TestARolloutWhoseObjectIsGone(t *testing.T) {
	for row, want := range map[int]string{1: "the object was not there", 5: "the object was not there",
		4: "no rollout", 7: "no rollout"} {
		if got := rolloutCell(row, clusterverdict.Step{}); got != want {
			t.Errorf("row %d: got %q, want %q", row, got, want)
		}
	}
}

// An alert that fired in two breaks is not "noticed", and the short line names it all the same.
func TestTheShortLineNamesWhatDoesNotCount(t *testing.T) {
	row := madeRow(1)
	row.Alerts.Rows = []noticed.AlertRow{{Name: "MadeHalf", Runs: noticed.PerVariant{2, 0, 0},
		Answered: row.Alerts.Answered}}
	want := "no alert that every break and no other run raised before the restart of the API server (9 of 9 runs " +
		"gave an answer); fired, but not counted as noticed: MadeHalf"
	if got := noticedCell(row); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// It fired in a run without an answer, which is no count. It did fire, so it is named.
	row.Alerts.Answered = noticed.PerVariant{3, 2, 3}
	row.Alerts.Rows = []noticed.AlertRow{{Name: "MadeUnanswered", Unanswered: noticed.PerVariant{0, 1, 0},
		Answered: row.Alerts.Answered}}
	if got := noticedCell(row); !strings.HasSuffix(got, "; fired, but not counted as noticed: MadeUnanswered") {
		t.Errorf("got %q", got)
	}
}

// The length of a step is that of the shortest run, in whole minutes, rounded down. The head speaks of
// all rows and a section of its row.
func TestTheLengthOfTheFirstStepComesFromTheRuns(t *testing.T) {
	made := eventful()
	for row, length := range map[int]int64{5: 22*60*second - 1, 7: 22 * 60 * second} {
		run := &made[row].Runs[4]
		run.Restarts = slices.Clone(run.Restarts)
		run.Restarts[0].Start = run.LastStart + length
	}
	text, err := tableOf(t, made)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "three steps: at least 21 minutes after the last request or outage") {
		t.Errorf("the head:\n%s", text[:1200])
	}
	for row, want := range map[string]int{"1": 23, "5": 21, "7": 22} {
		said := fmt.Sprintf("That restart came %d minutes or more after", want)
		if !strings.Contains(sectionOf(t, text, row), said) {
			t.Errorf("row %s does not say: %s", row, said)
		}
	}
	if strings.Contains(text, "20 minutes") || strings.Contains(text, "20m") {
		t.Errorf("the table speaks of 20 minutes, which no run took")
	}
}
