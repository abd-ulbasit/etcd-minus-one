package observe

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// short is a whole run in a few seconds at most. The names are those of DefaultSchedule.
var short = Schedule{Round: 5 * time.Millisecond, Quiet: 100 * time.Millisecond, Dense: 300 * time.Millisecond,
	Sparse: 100 * time.Millisecond, Wait: 600 * time.Millisecond, After: 100 * time.Millisecond,
	RestartLimit: 20 * time.Second, CloseLimit: 10 * time.Second}

func TestDefaultScheduleIsTheOneOfTheDesign(t *testing.T) {
	want := Schedule{Round: time.Second, Quiet: 35 * time.Second, Dense: time.Minute, Sparse: 10 * time.Second,
		Wait: 20 * time.Minute, After: time.Minute, RestartLimit: 3 * time.Minute, CloseLimit: 30 * time.Second}
	if got := DefaultSchedule(20 * time.Minute); got != want {
		t.Errorf("got %+v", got)
	}
}

// wholeRun plays one good run and reads both files back.
func wholeRun(t *testing.T) (*cluster, record.Observation, record.Metrics) {
	t.Helper()
	// Read so often that /metrics would be read during the restart too.
	return play(t, short, 10*time.Millisecond)
}

// play is wholeRun with its own schedule and its own time between two reads of /metrics.
func play(t *testing.T, s Schedule, every time.Duration) (*cluster, record.Observation, record.Metrics) {
	t.Helper()
	c := newCluster(t)
	c.every = every
	if err := c.Run(context.Background(), s, c.restartCommand()); err != nil {
		t.Fatal(err)
	}
	for _, w := range []*record.Writer{c.obs, c.met} {
		if err := w.End(); err != nil {
			t.Fatal(err)
		}
	}
	o, err := record.ReadObservation(c.obsPath)
	if err != nil {
		t.Fatal(err)
	}
	m, err := record.ReadMetrics(c.metPath)
	if err != nil {
		t.Fatal(err)
	}
	return c, o, m
}

func restartOf(t *testing.T, o record.Observation) record.Restart {
	t.Helper()
	var all []record.Restart
	for _, line := range o.Lines {
		if r, ok := line.(record.Restart); ok {
			all = append(all, r)
		}
	}
	if len(all) != 1 {
		t.Fatalf("%d restart lines", len(all))
	}
	return all[0]
}

// The writes are the four of the design and no more, in order, and the waits around them are kept.
func TestTheStepsOfARun(t *testing.T) {
	_, o, _ := wholeRun(t)
	writes := o.Writes()
	var got []string
	for _, w := range writes {
		got = append(got, w.Op+" "+w.Name)
	}
	if want := []string{"create keep", "create ghost", "delete ghost", "update keep"}; !slices.Equal(got, want) {
		t.Fatalf("writes %q", got)
	}
	var watches []string
	var opened int64
	var from []record.Watch // the two OPEN lines
	for _, w := range o.Watches() {
		watches = append(watches, w.Type+string(rune('0'+w.Watch)))
		if opened == 0 {
			opened = w.T
		}
		if w.Type == record.TypeOpen {
			from = append(from, w)
		}
	}
	if want := []string{"OPEN1", "CLOSED1", "OPEN2", "CLOSED2"}; !slices.Equal(watches, want) {
		t.Fatalf("watches %q", watches)
	}
	// Each watch starts from the list just before it: at its version, with its objects.
	for i, want := range []Listed{
		{"2", record.Objects{{Name: Ghost, Version: "2"}, {Name: Keep, Version: "1"}}},
		{"4", record.Objects{{Name: Keep, Version: "4"}}},
	} {
		if from[i].Version != want.Version || !reflect.DeepEqual(from[i].Objects, want.Objects) {
			t.Errorf("watch %d opened from version %q with %v, want %v", i+1, from[i].Version, from[i].Objects, want)
		}
	}
	restart, deleted := restartOf(t, o), writes[2]
	if d := time.Duration(deleted.Start-opened) * time.Microsecond; d < short.Quiet {
		t.Errorf("deleted %s after the watch opened", d)
	}
	if d := time.Duration(restart.Start-deleted.End) * time.Microsecond; d < short.Wait {
		t.Errorf("restarted %s after the delete", d)
	}
	if d := time.Duration(restart.Ready-restart.Start) * time.Microsecond; d < 200*time.Millisecond {
		t.Errorf("the restart line spans %s, but the command took at least 200ms", d)
	}
}

// Every round but number 0 is two gets and a list, numbered one after the other. There are rounds
// before the delete, between it and the restart, and after the restart, and no request is made while
// the API server restarts.
func TestTheRounds(t *testing.T) {
	_, o, _ := wholeRun(t)
	restart, deleted := restartOf(t, o), o.Writes()[2]
	var lone, inRounds []record.Answer
	for _, a := range o.Answers() {
		if a.End > restart.Start && a.Start < restart.Ready {
			t.Errorf("a request during the restart: %+v", a)
		}
		if a.Round == 0 {
			lone = append(lone, a)
		} else {
			inRounds = append(inRounds, a)
		}
	}
	var before, between, after int
	for i := 0; i < len(inRounds); i += 3 {
		if i+3 > len(inRounds) {
			t.Fatalf("a round is not whole: %+v", inRounds[i:])
		}
		round := inRounds[i : i+3]
		for j, want := range []string{"get keep", "get ghost", "list "} {
			if got := round[j].How + " " + round[j].Name; got != want || round[j].Round != i/3+1 || !round[j].OK {
				t.Fatalf("answer %d of round %d is %+v", j, i/3+1, round[j])
			}
		}
		switch start := round[0].Start; {
		case start < deleted.Start:
			before++
		case start > restart.Ready:
			after++
		default:
			between++
		}
	}
	if before == 0 || between == 0 || after == 0 {
		t.Errorf("rounds: %d before the delete, %d before the restart, %d after it", before, between, after)
	}
	// The lone lists: the one each watch starts from, and the one right after the delete.
	if len(lone) != 3 || lone[0].How != record.HowList || lone[1].How != record.HowList || lone[2].Start < restart.Ready {
		t.Fatalf("lone lists %+v", lone)
	}
	if lone[1].Start < deleted.End {
		t.Errorf("the list after the delete began before the delete was confirmed: %+v", lone[1])
	}
}

// roundsOf counts the rounds before the delete, from there to the restart, and after it.
func roundsOf(t *testing.T, o record.Observation) (before, between, after int) {
	t.Helper()
	restart, deleted := restartOf(t, o), o.Writes()[2]
	for _, a := range o.Answers() {
		if a.Round == 0 || a.Name != Keep {
			continue
		}
		switch {
		case a.Start < deleted.Start:
			before++
		case a.Start > restart.Ready:
			after++
		default:
			between++
		}
	}
	return before, between, after
}

// With the sparse rounds an hour apart, more than one round in a stretch of time means that it was
// read at the close distance. The stretches are long, so that a busy machine still fits two in.
func TestARunReadsCloselyAndForTheWholeTime(t *testing.T) {
	s := short
	s.Sparse = time.Hour
	s.Quiet, s.Dense, s.Wait, s.After = time.Second, time.Second, time.Second, time.Second
	_, o, _ := play(t, s, 10*time.Millisecond)
	if before, between, after := roundsOf(t, o); before < 2 || between < 2 || after < 2 {
		t.Errorf("rounds: %d before the delete, %d before the restart, %d after it", before, between, after)
	}
	var opened, closed int64
	for _, w := range o.Watches() {
		switch {
		case w.Watch == 2 && w.Type == record.TypeOpen:
			opened = w.T
		case w.Watch == 2 && w.Type == record.TypeClosed:
			closed = w.T
		}
	}
	if d := time.Duration(closed-opened) * time.Microsecond; d < s.After {
		t.Errorf("read for %s after the restart, want %s", d, s.After)
	}
}

// After the delete, a run reads one round in a dense time that is over at once, and one more when
// the sparse time begins. The next would be an hour later.
func TestARunGoesOverToSparseRounds(t *testing.T) {
	s := short
	s.Dense, s.Wait, s.Sparse = time.Nanosecond, 2*time.Second, time.Hour
	_, o, _ := play(t, s, 10*time.Millisecond)
	if _, between, _ := roundsOf(t, o); between != 2 {
		t.Errorf("%d rounds between the delete and the restart, want 2", between)
	}
}

// The list right after the delete is asked for before the update, which is therefore held here
// until that list arrives. The restart waits for its answer, also when its time has come.
func TestTheListAfterTheDelete(t *testing.T) {
	s := short
	s.Dense, s.Wait = 50*time.Millisecond, 50*time.Millisecond
	c := newCluster(t)
	came := make(chan struct{})
	var held atomic.Bool // only the first: a sync.Once would hold the next round's list too
	c.fault = func(what string, _ int, _ http.ResponseWriter, _ *http.Request) bool {
		switch {
		case what == "LIST" && slices.Contains(c.seen(), "DELETE ghost"):
			if held.CompareAndSwap(false, true) {
				close(came)
				time.Sleep(time.Second) // long past the time of the restart
			}
		case what == "PUT keep":
			select {
			case <-came:
			case <-time.After(8 * time.Second):
				t.Error("the update was sent before the list after the delete")
			}
		}
		return false
	}
	if err := c.Run(context.Background(), s, c.restartCommand()); err != nil {
		t.Fatal(err)
	}
	o := record.Observation{Lines: c.lines(t)}
	restart := restartOf(t, o)
	for _, a := range o.Answers() {
		if a.End > restart.Start && a.Start < restart.Ready {
			t.Errorf("a request during the restart: %+v", a)
		}
	}
}

// A watch that has ended stops the run, also when the time of the rounds is over too.
func TestAnEndedWatchIsNotOverlooked(t *testing.T) {
	c := newCluster(t)
	r := &run{client: c.Client, schedule: short, stopMetrics: func() {}}
	watch := &watching{number: 1, ended: make(chan struct{})}
	close(watch.ended)
	ctx := context.Background()
	for _, name := range []string{Keep, Ghost} {
		if err := c.Create(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	says := "watch 1 ended"
	if err := r.rounds(ctx, watch, time.Nanosecond, time.Hour); err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("rounds: error %v, want %q in it", err, says)
	}
	// An ended watch also stops rounds that have an hour to go: only its end can bring these back.
	done := make(chan error, 1)
	go func() { done <- r.rounds(ctx, watch, time.Hour, time.Hour) }()
	if err := wait(t, done); err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("rounds with time left: error %v, want %q in it", err, says)
	}
	err := r.restart(ctx, watch, c.restartCommand())
	if err == nil || !strings.Contains(err.Error(), says) || c.exists("down") {
		t.Errorf("restart: error %v, and the command ran: %v", err, c.exists("down"))
	}
}

// Rounds are close for the first minute after the delete and then far apart, up to the restart.
func TestHowOftenToReadAfterTheDelete(t *testing.T) {
	at := time.Now()
	for wait, want := range map[time.Duration][]phase{
		20 * time.Minute: {{at.Add(time.Minute), time.Second}, {at.Add(20 * time.Minute), 10 * time.Second}},
		30 * time.Second: {{at.Add(30 * time.Second), time.Second}, {at.Add(30 * time.Second), 10 * time.Second}},
	} {
		if got := DefaultSchedule(wait).afterDelete(at); !slices.Equal(got, want) {
			t.Errorf("wait %s: %v, want %v", wait, got, want)
		}
	}
}

// Neither half depends on how fast the Mac is: rounds an hour apart come once, and rounds close
// together go on until they are stopped.
func TestRoundsKeepTheDistanceAsked(t *testing.T) {
	c := newCluster(t)
	r := &run{client: c.Client}
	watch := &watching{number: 1, ended: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, name := range []string{Keep, Ghost} {
		if err := c.Create(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.rounds(ctx, watch, 50*time.Millisecond, time.Hour); err != nil || r.round != 1 {
		t.Fatalf("an hour apart: %d rounds, %v", r.round, err)
	}
	c.mu.Lock()
	c.fault = func(what string, before int, _ http.ResponseWriter, _ *http.Request) bool {
		if what == "LIST" && before == 3 { // the list of the third round from here
			cancel()
		}
		return false
	}
	c.mu.Unlock()
	if err := r.rounds(ctx, watch, time.Hour, time.Millisecond); err == nil || r.round != 4 {
		t.Errorf("a millisecond apart: %d rounds, %v", r.round, err)
	}
}

// The list right after the delete may be held back for as long as the twin holds the change. The
// update, which is the later message, must not wait for it.
func TestTheUpdateDoesNotWaitForTheListAfterTheDelete(t *testing.T) {
	c := newCluster(t)
	updated := make(chan struct{})
	c.fault = func(what string, before int, _ http.ResponseWriter, _ *http.Request) bool {
		switch {
		case what == "PUT keep":
			close(updated)
		case what == "LIST" && before > 0 && slices.Contains(c.seen(), "DELETE ghost"):
			select { // the first list after the delete waits for the update, or gives up
			case <-updated:
			case <-time.After(8 * time.Second):
				t.Error("the update waited for a list")
			}
		}
		return false
	}
	if err := c.Run(context.Background(), short, c.restartCommand()); err != nil {
		t.Fatal(err)
	}
}

// noticed wants a reading before the delete, one up to the restart, and nothing during it.
func TestTheMetricsCanBeJudged(t *testing.T) {
	_, o, m := wholeRun(t)
	// The log of the API server only has to reach from before the run to after it.
	line := func(at time.Time) string {
		return "I" + at.UTC().Format("0102 15:04:05.000000") + "       1 a.go:1] up\n"
	}
	log := line(time.Now().Add(-time.Hour)) + line(time.Now().Add(time.Hour))
	restart := restartOf(t, o)
	deleted := slices.IndexFunc(o.Writes(), func(w record.Write) bool { return w.Op == record.OpDelete })
	window := noticed.Window{Change: record.OpDelete, From: o.Writes()[deleted].Start, To: restart.Start}
	if _, err := noticed.Signals(o.Run.ID, window, m, strings.NewReader(log)); err != nil {
		t.Error(err)
	}
	after := 0
	for _, line := range m.Lines {
		if line.T > restart.Start && line.T < restart.Ready {
			t.Errorf("metrics were read during the restart: %+v", line)
		}
		if line.T > restart.Ready {
			after++
		}
	}
	if after == 0 {
		t.Error("metrics were not read again after the restart")
	}
}

// The counters start at 0 again at the restart, so a run reads them once more just before it. Here
// the reader beside the steps does not come round again, so only that reading can follow the delete.
func TestTheMetricsAreReadOnceMoreBeforeTheRestart(t *testing.T) {
	_, o, m := play(t, short, time.Hour)
	restart, deleted := restartOf(t, o), o.Writes()[2]
	if !slices.ContainsFunc(m.Lines, func(l record.Metric) bool { return l.T > deleted.End && l.T < restart.Start }) {
		t.Error("metrics were not read between the delete and the restart")
	}
}
