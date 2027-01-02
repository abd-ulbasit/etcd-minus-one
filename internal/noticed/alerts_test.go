package noticed

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func firing(name string) record.Alert {
	return record.Alert{Name: name, State: record.AlertFiring, Object: "default/web-0"}
}

// heardAll is the alerts.jsonl of a run with data all the time: a reading every 30 seconds from the
// first request to 300 seconds after the restart, none with an alert but our own rule.
func heardAll() record.Alerts {
	a := record.Alerts{Run: record.Run{ID: runID}}
	for seconds := 0; seconds <= 1500; seconds += 30 {
		a.Lines = append(a.Lines, record.Reading{T: at(seconds), Data: true, Alerts: record.AlertList{firing(OwnAlert)}})
	}
	return a
}

// with adds the alert to the reading at the given second.
func with(a record.Alerts, seconds int, alert record.Alert) record.Alerts {
	for i := range a.Lines {
		if a.Lines[i].T == at(seconds) {
			a.Lines[i].Alerts = append(a.Lines[i].Alerts, alert)
			return a
		}
	}
	panic("no reading at that second")
}

// changed keeps the readings for which keep says yes.
func changed(a record.Alerts, keep func(seconds int, r *record.Reading) bool) record.Alerts {
	var lines []record.Reading
	for _, r := range a.Lines {
		if keep(int((r.T-at(0))/time.Second.Microseconds()), &r) {
			lines = append(lines, r)
		}
	}
	a.Lines = lines
	return a
}

func alertNamed(name string) Set { return Set{{Kind: AlertSignal, Name: name}: true} }

func TestWhatFired(t *testing.T) {
	pending := record.Alert{Name: "A", State: record.AlertPending, Object: "x"}
	cases := []struct {
		name         string
		alerts       record.Alerts
		fired, later Set
	}{
		{"at the first request", with(heardAll(), 0, firing("A")), alertNamed("A"), Set{}},
		{"at the restart", with(heardAll(), 1200, firing("A")), alertNamed("A"), Set{}},
		{"after the restart only", with(heardAll(), 1230, firing("A")), Set{}, alertNamed("A")},
		{"only pending", with(with(heardAll(), 60, pending), 1260, pending), Set{}, Set{}},
		{"our own rule", with(with(heardAll(), 60, firing(OwnAlert)), 1260, firing(OwnAlert)), Set{}, Set{}},
		{"before the first request only", record.Alerts{Lines: append([]record.Reading{
			{T: at(-30), Data: true, Alerts: record.AlertList{firing("A")}}}, heardAll().Lines...)}, Set{}, Set{}},
	}
	for _, c := range cases {
		got := hear(window(), at(1500), c.alerts.Lines)
		if !got.Answered || !reflect.DeepEqual(got.Fired, c.fired) || !reflect.DeepEqual(got.Later, c.later) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
}

func TestNoAnswer(t *testing.T) {
	// base has an alert in the window and one after it: a run without an answer counts none in the
	// window, and still lists the later one.
	base := func() record.Alerts { return with(with(heardAll(), 60, firing("A")), 1260, firing("B")) }
	noData := func(at int) func(int, *record.Reading) bool {
		return func(s int, r *record.Reading) bool { r.Data = s != at; return true }
	}
	without := func(from, to int) func(int, *record.Reading) bool {
		return func(s int, _ *record.Reading) bool { return s < from || s > to }
	}
	// ownRule leaves our rule out of the reading at that second, or gives it another state.
	ownRule := func(at int, state string) func(int, *record.Reading) bool {
		return func(s int, r *record.Reading) bool {
			if s == at {
				others := slices.DeleteFunc(slices.Clone(r.Alerts), func(a record.Alert) bool { return a.Name == OwnAlert })
				if state != "" {
					others = append(others, record.Alert{Name: OwnAlert, State: state, Object: "x"})
				}
				r.Alerts = others
			}
			return true
		}
	}
	cases := []struct {
		name string
		keep func(int, *record.Reading) bool
		why  string // "" for an answer
	}{
		{"all there", without(-1, -1), ""},
		{"no data in the middle", noData(600), "data is false"},
		{"no data in a reading that lists an alert", noData(60), "data is false"},
		{"our rule not firing", ownRule(600, ""), "our own rule is not firing"},
		{"our rule only pending", ownRule(600, record.AlertPending), "our own rule is not firing"},
		{"our rule not firing after the restart", ownRule(1230, ""), ""},
		{"no data at the first request", noData(0), "data is false"},
		{"no data at the restart", noData(1200), "data is false"},
		{"no data after the restart", noData(1230), ""},
		{"one reading lost", without(600, 600), "no reading for more than 45s"},
		{"starts late", without(0, 30), "no reading for more than 45s"},
		{"starts 30s late", without(0, 0), ""},
		{"ends before the step does", without(1170, 1500), "no reading for more than 45s"},
		{"ends 30s before", without(1200, 1500), ""},
		{"only readings after the restart", without(0, 1200), "no reading for more than 45s"},
		{"no reading at all", without(0, 1500), "no reading for more than 45s"},
	}
	for _, c := range cases {
		file := changed(base(), c.keep)
		got := hear(window(), at(1500), file.Lines)
		// What fired after the restart is listed whether the run gave an answer or not.
		later := Set{}
		if slices.ContainsFunc(file.Lines, func(r record.Reading) bool { return r.T == at(1260) }) {
			later = alertNamed("B")
		}
		if !reflect.DeepEqual(got.Later, later) {
			t.Errorf("%s: later: got %v, want %v", c.name, got.Later, later)
		}
		// What fired in a run without an answer is kept apart, not dropped.
		unanswered := Set{}
		if c.why != "" && slices.ContainsFunc(file.Lines, func(r record.Reading) bool { return r.T == at(60) }) {
			unanswered = alertNamed("A")
		}
		if !reflect.DeepEqual(got.Unanswered, unanswered) {
			t.Errorf("%s: unanswered: got %v, want %v", c.name, got.Unanswered, unanswered)
		}
		if c.why == "" {
			if !got.Answered || got.Why != "" || !reflect.DeepEqual(got.Fired, alertNamed("A")) {
				t.Errorf("%s: got %+v", c.name, got)
			}
			continue
		}
		if got.Answered || !strings.Contains(got.Why, c.why) || len(got.Fired) != 0 {
			t.Errorf("%s: want %q, got %+v", c.name, c.why, got)
		}
	}
}

// Exactly 45 seconds is no gap, a microsecond more is one, at both ends and between.
func TestReadingGapEdges(t *testing.T) {
	gap := maxReadingGap.Microseconds()
	w := Window{From: at(0), To: at(0) + 3*gap}
	for _, late := range []int{0, 1, 2, 3} {
		times := []int64{w.From + gap, w.From + 2*gap, w.To}
		if late < 3 {
			times[late]++
		}
		if late == 2 {
			times = []int64{w.From + gap, w.From + 2*gap - 1} // the last one too early
		}
		var lines []record.Reading
		for _, x := range times {
			lines = append(lines, record.Reading{T: x, Data: true, Alerts: record.AlertList{firing(OwnAlert)}})
		}
		if got := hear(w, w.To, lines); got.Answered != (late == 3) {
			t.Errorf("case %d: got %+v", late, got)
		}
	}
}

// A run had data after the restart when one reading there had it, with our rule firing.
func TestHeardLater(t *testing.T) {
	after := func(data bool, alerts ...record.Alert) (heard, missing bool) {
		a := changed(heardAll(), func(s int, r *record.Reading) bool {
			if s > 1200 {
				r.Data, r.Alerts = data, alerts
			}
			return true
		})
		got := hear(window(), at(1500), a.Lines)
		return got.HeardLater, got.LaterGap
	}
	own := firing(OwnAlert)
	for _, c := range []struct {
		data   bool
		alerts []record.Alert
		want   bool // data, and so no gap
	}{{true, []record.Alert{own}, true}, {false, []record.Alert{own}, false}, {true, nil, false},
		{true, []record.Alert{firing("A")}, false}} {
		if heard, missing := after(c.data, c.alerts...); heard != c.want || missing == c.want {
			t.Errorf("data %v, alerts %v: got heard %v, gap %v", c.data, c.alerts, heard, missing)
		}
	}
	one := changed(heardAll(), func(s int, r *record.Reading) bool { r.Data = s != 1260; return true })
	if got := hear(window(), at(1500), one.Lines); !got.HeardLater || !got.LaterGap {
		t.Errorf("one reading after the restart without data: got %+v", got)
	}
	early := changed(heardAll(), func(s int, _ *record.Reading) bool { return s <= 1200 })
	if hear(window(), at(1500), early.Lines).HeardLater {
		t.Error("no reading after the restart, and still data")
	}
}

// Readings from before the first request say nothing and hide nothing that comes after them.
func TestReadingsBeforeTheWindow(t *testing.T) {
	a := with(heardAll(), 60, firing("A"))
	a.Lines = append(a.Lines, record.Reading{T: at(-30), Alerts: record.AlertList{firing("Early")}})
	if got := hear(window(), at(1500), a.Lines); !got.Answered || !reflect.DeepEqual(got.Fired, alertNamed("A")) {
		t.Errorf("got %+v", got)
	}
}

// The reason says when, from the first request on.
func TestWhySaysWhen(t *testing.T) {
	a := changed(heardAll(), func(s int, r *record.Reading) bool { r.Data = s != 630; return true })
	if got := hear(window(), at(1500), a.Lines).Why; got != "data is false 10m30s after the delete" {
		t.Errorf("got %q", got)
	}
	// The earlier of two troubles is the one that is named.
	b := changed(heardAll(), func(s int, r *record.Reading) bool { r.Data = s != 630; return s < 300 || s > 360 })
	if got := hear(window(), at(1500), b.Lines).Why; got != "no reading for more than 45s, from 4m30s after the delete" {
		t.Errorf("a gap before a reading without data: got %q", got)
	}
}

// An alert that needs longer than the window is only pending when the API server is restarted.
func TestPendingAtTheRestart(t *testing.T) {
	pending := func(name string) record.Alert {
		return record.Alert{Name: name, State: record.AlertPending, Object: "x"}
	}
	cases := []struct {
		name    string
		alerts  record.Alerts
		pending Set
	}{
		{"in the last reading, at the restart", with(heardAll(), 1200, pending("A")), alertNamed("A")},
		{"in an earlier reading only", with(heardAll(), 1170, pending("A")), Set{}},
		{"after the restart only", with(heardAll(), 1230, pending("A")), Set{}},
		{"fired, not pending", with(heardAll(), 1200, firing("A")), Set{}},
		{"our own rule", with(heardAll(), 1200, pending(OwnAlert)), Set{}},
		{"the last reading is 30s before the restart", changed(with(heardAll(), 1170, pending("A")),
			func(s int, _ *record.Reading) bool { return s != 1200 }), alertNamed("A")},
		{"in a run without an answer", changed(with(heardAll(), 1200, pending("A")),
			func(s int, r *record.Reading) bool { r.Data = s != 600; return true }), alertNamed("A")},
		{"of two readings at the same time both count", record.Alerts{Lines: append(
			with(heardAll(), 1200, pending("A")).Lines,
			record.Reading{T: at(1200), Data: true, Alerts: record.AlertList{pending("B")}})},
			Set{{Kind: AlertSignal, Name: "A"}: true, {Kind: AlertSignal, Name: "B"}: true}},
		{"firing for one Pod, pending for another", with(with(heardAll(), 1200, firing("A")), 1200, pending("A")),
			alertNamed("A")},
		{"the last reading has no data", changed(with(heardAll(), 1200, pending("A")),
			func(s int, r *record.Reading) bool { r.Data = s != 1200; return true }), alertNamed("A")},
		{"a reading at the first request", record.Alerts{Lines: []record.Reading{
			{T: at(0), Data: true, Alerts: record.AlertList{pending("A")}}}}, alertNamed("A")},
		{"the last reading is from before the first request", record.Alerts{Lines: []record.Reading{
			{T: at(-30), Data: true, Alerts: record.AlertList{pending("A")}}}}, Set{}},
	}
	for _, c := range cases {
		got := hear(window(), at(1500), c.alerts.Lines)
		if !reflect.DeepEqual(got.Pending, c.pending) {
			t.Errorf("%s: pending: got %v, want %v", c.name, got.Pending, c.pending)
		}
		fires := c.name == "fired, not pending" || c.name == "firing for one Pod, pending for another"
		if !fires && len(got.Fired) != 0 {
			t.Errorf("%s: pending was counted as fired: %v", c.name, got.Fired)
		}
	}
}

// After the restart the readings must go on to the end of the run, with the same rule as before it.
// Else "no alert after the restart" rests on readings that nobody took.
func TestGapAfterTheRestart(t *testing.T) {
	without := func(from, to int) record.Alerts {
		return changed(heardAll(), func(s int, _ *record.Reading) bool { return s < from || s > to })
	}
	// after has readings every 30 seconds up to 1230, then the next one so many seconds later.
	after := func(silence int) record.Alerts {
		a := without(1260, 1500)
		for s := 1230 + silence; s < 1500+silence; s += 30 {
			a.Lines = append(a.Lines, record.Reading{T: at(s), Data: true, Alerts: record.AlertList{firing(OwnAlert)}})
		}
		return a
	}
	none := "no reading for more than 45s, from "
	cases := []struct {
		name   string
		end    int
		alerts record.Alerts
		why    string // "" for no gap
	}{
		{"all there", 1500, heardAll(), ""},
		{"stops 90s after the restart", 1500, without(1320, 1500), none + "1m30s after the restart of the API server"},
		{"a hole of 4 minutes", 1500, without(1260, 1440), none + "30s after the restart of the API server"},
		{"46 seconds", 1500, after(46), none + "30s after the restart of the API server"},
		{"44 seconds", 1500, after(44), ""},
		{"no reading after the restart", 1500, without(1230, 1500), none + "0s after the restart of the API server"},
		{"the run went on", 1600, heardAll(), none + "5m0s after the restart of the API server"},
		{"data false", 1500, changed(heardAll(), func(s int, r *record.Reading) bool { r.Data = s != 1290; return true }),
			"data is false 1m30s after the restart of the API server"},
		{"data false when the run is over", 1440,
			changed(heardAll(), func(s int, r *record.Reading) bool { r.Data = s != 1500; return true }),
			"data is false 5m0s after the restart of the API server"},
		{"nothing known after the restart", 1200, heardAll(),
			"cluster.jsonl has no round after the restart of the API server"},
	}
	for _, c := range cases {
		got := hear(window(), at(c.end), c.alerts.Lines)
		if got.LaterWhy != c.why || got.LaterGap != (c.why != "") {
			t.Errorf("%s: got %q, gap %v", c.name, got.LaterWhy, got.LaterGap)
		}
	}
}

// The order of the readings in the file says nothing.
func TestReadingOrder(t *testing.T) {
	a := with(with(heardAll(), 60, firing("A")), 1260, firing("B"))
	gone := changed(heardAll(), func(s int, _ *record.Reading) bool { return s != 600 })
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 0))
	for _, file := range []record.Alerts{a, gone} {
		want := hear(window(), at(1500), file.Lines)
		for range 100 {
			lines := slices.Clone(file.Lines)
			random.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
			if got := hear(window(), at(1500), lines); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		}
	}
}

// Up to 45 seconds of silence before the restart and as much after it were 90 seconds that nobody
// looked at, and neither side saw it. The hole is measured from one reading to the next.
func TestAHoleAroundTheRestart(t *testing.T) {
	own := record.AlertList{firing(OwnAlert)}
	// around has readings every 30 seconds, but none between last and first, given in seconds.
	around := func(last, first float64) []record.Reading {
		file := changed(heardAll(), func(s int, _ *record.Reading) bool {
			return float64(s) < last-1 || float64(s) > first+1
		})
		return append(file.Lines, record.Reading{T: at(0) + int64(last*1e6), Data: true, Alerts: own},
			record.Reading{T: at(0) + int64(first*1e6), Data: true, Alerts: own})
	}
	const hole = "no reading for more than 45s around the restart of the API server: from "
	for _, c := range []struct {
		name        string
		last, first float64 // seconds after the first request, the restart is at 1200
		why         string
	}{
		{"30 seconds, as readings are", 1195, 1225, ""},
		{"45 seconds", 1180, 1225, ""},
		{"a little more", 1180, 1225.000001, hole + "20s before it to 25.000001s after it"},
		{"one reading lost", 1170, 1230, hole + "30s before it to 30s after it"},
		{"nearly 90 seconds", 1156, 1244, hole + "44s before it to 44s after it"},
		{"a reading at the restart itself", 1200, 1246, hole + "0s before it to 46s after it"},
	} {
		got := hear(window(), at(1500), around(c.last, c.first))
		// What fired in the hole may have fired before the restart or after it: neither side is whole.
		if got.Why != c.why || got.LaterWhy != c.why || got.Answered != (c.why == "") || got.LaterGap != (c.why != "") {
			t.Errorf("%s: answered %v %q, later gap %v %q", c.name, got.Answered, got.Why, got.LaterGap, got.LaterWhy)
		}
	}
}

// Without a reading before the restart there is no hole to measure. The window has its own reason,
// and the time after the restart is covered.
func TestNoReadingBeforeTheRestart(t *testing.T) {
	file := changed(heardAll(), func(s int, _ *record.Reading) bool { return s > 1200 })
	file.Lines = append(file.Lines, record.Reading{T: at(-30), Data: true, Alerts: record.AlertList{firing(OwnAlert)}})
	got := hear(window(), at(1500), file.Lines)
	if got.Answered || strings.Contains(got.Why, "around") || got.LaterGap || !got.HeardLater {
		t.Errorf("got %+v", got)
	}
}

// A reading at the first request is one of the window. In a window this short it can be the only one.
func TestAHoleFromTheFirstRequest(t *testing.T) {
	short := window()
	short.To = at(30)
	file := changed(heardAll(), func(s int, _ *record.Reading) bool { return s == 0 || s >= 60 })
	got := hear(short, at(1500), file.Lines)
	const why = "around the restart of the API server: from 30s before it to 30s after it"
	if got.Answered || !strings.Contains(got.Why, why) || !strings.Contains(got.LaterWhy, why) {
		t.Errorf("%q and %q", got.Why, got.LaterWhy)
	}
}

// A gap in the window does not hide one after the restart: each side has its own reason.
func TestAGapOnEachSide(t *testing.T) {
	file := changed(heardAll(), func(s int, _ *record.Reading) bool { return s != 600 && s != 1350 })
	got := hear(window(), at(1500), file.Lines)
	if got.Answered || !strings.Contains(got.Why, "from 9m30s after the delete") || !got.LaterGap ||
		!strings.Contains(got.LaterWhy, "from 2m0s after the restart") {
		t.Errorf("%q and %q", got.Why, got.LaterWhy)
	}
}
