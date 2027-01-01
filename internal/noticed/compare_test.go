package noticed

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// runs makes three runs: answered of them give an answer, and the first fired of those raise name.
// A run without an answer raises nothing here.
func runs(answered, fired int, name string) []Raised {
	all := make([]Raised, runsPerVariant)
	for i := range all {
		all[i] = Raised{Signals: Set{}, Alerts: Heard{Answered: i < answered, Fired: Set{}, Unanswered: Set{},
			Later: Set{}, HeardLater: true}}
		if i < fired {
			all[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: name}] = true
		}
	}
	return all
}

func compare(t *testing.T, breaks, twins, clean []Raised) Compared {
	t.Helper()
	got, err := CompareCluster(breaks, twins, clean)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func lines[T interface{ String() string }](rows []T) []string {
	var all []string
	for _, row := range rows {
		all = append(all, row.String())
	}
	return all
}

// Every alert that fired is listed, also one that every run raised.
func TestFourAlerts(t *testing.T) {
	var breaks, twins, clean [3]Raised
	for i := range 3 {
		for _, group := range []*[3]Raised{&breaks, &twins, &clean} {
			group[i] = runs(3, 0, "")[0]
			group[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "Always"}] = true
		}
		breaks[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "Break"}] = true
		breaks[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AlsoATwin"}] = true
		breaks[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AllTwins"}] = true
		twins[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AllTwins"}] = true
	}
	twins[1].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AlsoATwin"}] = true
	for i := range 3 {
		breaks[i].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AndOneClean"}] = true
	}
	clean[2].Alerts.Fired[Signal{Kind: AlertSignal, Name: "AndOneClean"}] = true
	got := compare(t, breaks[:], twins[:], clean[:]).Alerts
	want := []string{"alert AllTwins: 3 of 3 breaks, 3 of 3 twins, 0 of 3 clean runs",
		"alert AlsoATwin: 3 of 3 breaks, 1 of 3 twins, 0 of 3 clean runs",
		"alert Always: 3 of 3 breaks, 3 of 3 twins, 3 of 3 clean runs",
		"alert AndOneClean: 3 of 3 breaks, 0 of 3 twins, 1 of 3 clean runs",
		"alert Break: noticed: 3 of 3 breaks, 0 of 3 twins, 0 of 3 clean runs"}
	if !reflect.DeepEqual(lines(got.Rows), want) || len(got.After) != 0 {
		t.Fatalf("got %q", lines(got.Rows))
	}
	if who := got.Who(); who != "alerts before the restart of the API server: Break (9 of 9 runs gave an answer)" {
		t.Fatalf("got %q", who)
	}
}

// A run without an answer never lets an alert count as noticed, nor the row say that nobody did.
func TestNoAnswerInOneRun(t *testing.T) {
	cases := []struct {
		name                 string
		breaks, twins, clean []Raised
		who                  string
		rows                 []string
	}{
		{"a break", runs(2, 2, "A"), runs(3, 0, "A"), runs(3, 0, "A"),
			"no answer about alerts: 8 of 9 runs gave one (breaks 2 of 3, twins 3 of 3, clean runs 3 of 3)",
			[]string{"alert A: 2 of 2 breaks, 0 of 3 twins, 0 of 3 clean runs, of those with an answer"}},
		{"a break, and no alert at all", runs(2, 0, "A"), runs(3, 0, "A"), runs(3, 0, "A"),
			"no answer about alerts: 8 of 9 runs gave one (breaks 2 of 3, twins 3 of 3, clean runs 3 of 3)", nil},
		{"a twin", runs(3, 3, "A"), runs(2, 0, "A"), runs(3, 0, "A"),
			"no answer about alerts: 8 of 9 runs gave one (breaks 3 of 3, twins 2 of 3, clean runs 3 of 3)",
			[]string{"alert A: 3 of 3 breaks, 0 of 2 twins, 0 of 3 clean runs, of those with an answer"}},
		{"a clean run", runs(3, 3, "A"), runs(3, 0, "A"), runs(2, 0, "A"),
			"no answer about alerts: 8 of 9 runs gave one (breaks 3 of 3, twins 3 of 3, clean runs 2 of 3)",
			[]string{"alert A: 3 of 3 breaks, 0 of 3 twins, 0 of 2 clean runs, of those with an answer"}},
		{"nothing measured", runs(0, 0, "A"), runs(0, 0, "A"), runs(0, 0, "A"),
			"no answer about alerts: 0 of 9 runs gave one (breaks 0 of 3, twins 0 of 3, clean runs 0 of 3)", nil},
		{"nothing fired", runs(3, 0, "A"), runs(3, 0, "A"), runs(3, 0, "A"),
			"no alert that every break and no other run raised before the restart of the API server (9 of 9 runs gave an answer)", nil},
	}
	for _, c := range cases {
		got := compare(t, c.breaks, c.twins, c.clean).Alerts
		if got.Who() != c.who || !reflect.DeepEqual(lines(got.Rows), c.rows) {
			t.Errorf("%s: got %q and %q", c.name, got.Who(), lines(got.Rows))
		}
	}
}

func TestAlertInARunWithoutAnAnswer(t *testing.T) {
	breaks, twins := runs(2, 2, "A"), runs(1, 0, "")
	breaks[2].Alerts.Unanswered[Signal{Kind: AlertSignal, Name: "A"}] = true
	twins[1].Alerts.Unanswered[Signal{Kind: AlertSignal, Name: "Only"}] = true
	twins[2].Alerts.Unanswered[Signal{Kind: AlertSignal, Name: "Only"}] = true
	got := compare(t, breaks, twins, runs(3, 0, "")).Alerts
	want := []string{"alert A: 2 of 2 breaks, 0 of 1 twins, 0 of 3 clean runs, of those with an answer" +
		", and in a run without an answer: breaks 1, twins 0, clean runs 0",
		"alert Only: 0 of 2 breaks, 0 of 1 twins, 0 of 3 clean runs, of those with an answer" +
			", and in a run without an answer: breaks 0, twins 2, clean runs 0"}
	if !reflect.DeepEqual(lines(got.Rows), want) {
		t.Fatalf("got %q", lines(got.Rows))
	}
}

func TestAfterTheRestartIsListedAndNotCounted(t *testing.T) {
	breaks, twins, clean := runs(3, 0, ""), runs(3, 0, ""), runs(2, 0, "")
	later := Signal{Kind: AlertSignal, Name: "Late"}
	breaks[0].Alerts.Later[later] = true
	clean[2].Alerts.Later[later] = true // a run without an answer saw it all the same
	twins[0].Alerts.HeardLater = false  // saw it in a reading without data, and had no other
	twins[0].Alerts.Later[later] = true
	breaks[1].Alerts.HeardLater = false
	// In every break and no other run: it is still not noticed.
	for i := range breaks {
		breaks[i].Alerts.Later[Signal{Kind: AlertSignal, Name: "Every"}] = true
	}
	got := compare(t, breaks, twins, clean).Alerts
	want := []string{"alert Every, after a restart, not counted: 2 of 2 breaks with data, 0 of 2 twins with data, " +
		"0 of 3 clean runs with data, and in runs without data: breaks 1, twins 0, clean runs 0",
		"alert Late, after a restart, not counted: 1 of 2 breaks with data, 0 of 2 twins with data, " +
			"1 of 3 clean runs with data, and in runs without data: breaks 0, twins 1, clean runs 0"}
	if len(got.Rows) != 0 || !reflect.DeepEqual(lines(got.After), want) {
		t.Fatalf("got %q and %q", lines(got.Rows), lines(got.After))
	}
	// With data in every run too, where a row of the window would be noticed.
	breaks, twins, clean = runs(3, 0, ""), runs(3, 0, ""), runs(3, 0, "")
	for i := range breaks {
		breaks[i].Alerts.Later[later] = true
	}
	if after := compare(t, breaks, twins, clean).Alerts.After; len(after) != 1 || after[0].Noticed() {
		t.Errorf("an alert after a restart was noticed: %q", lines(after))
	}
}

func TestPendingIsListedAndNeverNoticed(t *testing.T) {
	breaks, twins, clean := runs(3, 0, ""), runs(3, 0, ""), runs(2, 0, "")
	slow := Signal{Kind: AlertSignal, Name: "Slow"}
	for i := range breaks {
		breaks[i].Alerts.Pending = Set{slow: true}
	}
	clean[2].Alerts.Pending = Set{slow: true}
	got := compare(t, breaks, twins, clean).Alerts
	want := []string{"alert Slow, pending before the restart, not counted: 3 of 3 breaks, 0 of 3 twins, " +
		"0 of 2 clean runs, of those with an answer, and in a run without an answer: breaks 0, twins 0, clean runs 1"}
	if !reflect.DeepEqual(lines(got.Pending), want) || len(got.Rows) != 0 || len(got.After) != 0 {
		t.Fatalf("got %q, rows %q, after %q", lines(got.Pending), lines(got.Rows), lines(got.After))
	}
	// With an answer from every run, where a row of what fired would be noticed.
	clean = runs(3, 0, "")
	got = compare(t, breaks, twins, clean).Alerts
	if len(got.Pending) != 1 || got.Pending[0].Noticed() {
		t.Errorf("a pending alert was noticed: %q", lines(got.Pending))
	}
	if who := got.Who(); who != "no alert that every break and no other run raised before the restart of the API server "+
		"(9 of 9 runs gave an answer)" {
		t.Errorf("got %q", who)
	}
}

// With no alert listed after the restart, the reader must know whether anybody was measuring.
func TestWhoHadDataAfterTheRestart(t *testing.T) {
	unknown := "what is not listed is not known"
	cases := []struct {
		name string
		set  func(breaks, twins, clean []Raised)
		want string
	}{
		{"all", func(_, _, _ []Raised) {},
			"9 of 9 runs had data there (breaks 3 of 3, twins 3 of 3, clean runs 3 of 3)"},
		{"some runs without", func(b, w, _ []Raised) {
			b[0].Alerts.HeardLater, w[1].Alerts.HeardLater, w[2].Alerts.HeardLater = false, false, false
		}, "6 of 9 runs had data there (breaks 2 of 3, twins 1 of 3, clean runs 3 of 3); " + unknown},
		{"a gap after the restart in one run", func(_, _, c []Raised) { c[2].Alerts.LaterGap = true },
			"8 of 9 runs had data there (breaks 3 of 3, twins 3 of 3, clean runs 2 of 3); " + unknown},
		{"no run", func(b, w, c []Raised) {
			for _, run := range slices.Concat(b, w, c) {
				run.Alerts.Later[Signal{Kind: AlertSignal, Name: "A"}] = true
			}
			for _, group := range [][]Raised{b, w, c} {
				for i := range group {
					group[i].Alerts.HeardLater = false
				}
			}
		}, "no run had data there, so " + unknown},
	}
	for _, c := range cases {
		breaks, twins, clean := runs(3, 0, ""), runs(3, 0, ""), runs(3, 0, "")
		c.set(breaks, twins, clean)
		got := compare(t, breaks, twins, clean).Alerts
		if want := "alerts after a restart: " + c.want; got.AfterRestart() != want {
			t.Errorf("%s: got %q", c.name, got.AfterRestart())
		}
	}
}

// Counters and log lines are compared as in milestone 2, whatever the alerts say. And an alert is
// noticed exactly when the other signals would be, and every run gave an answer.
func TestCompareClusterAgreesWithCompare(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 0))
	for range 2000 {
		var groups [3][]Raised
		var sets, alerts [3][]Set
		fired := map[string]bool{}
		for g := range groups {
			groups[g] = runs(max(random.IntN(12)-8, 0)+3*min(random.IntN(4), 1), 0, "")
			for i := range groups[g] {
				for _, name := range []string{"a", "b", "c"} {
					if random.IntN(2) == 0 {
						groups[g][i].Signals[Signal{Kind: Metric, Name: name}] = true
					}
					if random.IntN(4) <= 2-g && groups[g][i].Alerts.Answered || g == 0 && name == "a" {
						groups[g][i].Alerts.Fired[Signal{Kind: AlertSignal, Name: name}] = true
						fired[name] = true
					}
				}
				sets[g] = append(sets[g], groups[g][i].Signals)
				alerts[g] = append(alerts[g], groups[g][i].Alerts.Fired)
			}
		}
		got := compare(t, groups[0], groups[1], groups[2])
		want, _ := Compare(sets[0], sets[1], sets[2])
		if !slices.Equal(got.Signals, want) {
			t.Fatalf("signals: got %v, want %v", got.Signals, want)
		}
		if len(got.Alerts.Rows) != len(fired) {
			t.Fatalf("alerts: %q, but these fired: %v", lines(got.Alerts.Rows), fired)
		}
		answered := got.Alerts.Answered
		all := answered == PerVariant{3, 3, 3}
		old, _ := Compare(alerts[0], alerts[1], alerts[2])
		for _, row := range got.Alerts.Rows {
			noticed := slices.ContainsFunc(old, func(r Row) bool { return r.Name == row.Name && r.Noticed() })
			if row.Noticed() != (all && noticed) {
				t.Fatalf("%+v: %s", answered, row)
			}
		}
		if !all && !strings.HasPrefix(got.Alerts.Who(), "no answer") {
			t.Fatalf("%+v: said %q", answered, got.Alerts.Who())
		}
	}
}

func TestCompareClusterWantsThreeOfEach(t *testing.T) {
	three := runs(3, 0, "")
	if _, err := CompareCluster(three[:2], three, three); err == nil {
		t.Fatal("2 breaks were accepted")
	}
}

func TestClusterNote(t *testing.T) {
	for _, said := range []string{"first request", "restart of the API server", "Pending", "no answer", "Gauges",
		"recording rule", "after a restart", "pending at the restart", "at least 20 minutes after the last request"} {
		if !strings.Contains(ClusterNote(), said) {
			t.Errorf("the note does not speak of %q: %s", said, ClusterNote())
		}
	}
}
