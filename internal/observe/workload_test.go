package observe

import (
	"context"
	"net/http"
	"slices"
	"strings"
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
	c := newCluster(t)
	if err := c.Run(context.Background(), short, c.restartCommand()); err != nil {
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
	for _, w := range o.Watches() {
		watches = append(watches, w.Type+string(rune('0'+w.Watch)))
		if opened == 0 {
			opened = w.T
		}
	}
	if want := []string{"OPEN1", "CLOSED1", "OPEN2", "CLOSED2"}; !slices.Equal(watches, want) {
		t.Errorf("watches %q", watches)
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
	if _, err := noticed.Signals(o, m, strings.NewReader(log)); err != nil {
		t.Error(err)
	}
	restart := restartOf(t, o)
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
