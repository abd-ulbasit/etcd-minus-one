package clusterrun

// Whole runs of row 4 against the fake Prometheus, and what is in alerts.jsonl afterwards.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/questions"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

type heard struct {
	prom     *fakeProm
	readings []record.Reading
	said     string
	from, to int64 // from the first request of the row to the restart of the API server
	end      int64 // of the last round
	cluster  record.Cluster
}

// hear plays a run. plant gets the time at which the run begins.
func hear(t *testing.T, plant func(p *fakeProm, began int64)) heard {
	t.Helper()
	return hearWith(t, func(p *fakeProm, _ *fakeNode) {
		if plant != nil {
			plant(p, epoch)
		}
	})
}

func hearWith(t *testing.T, plant func(*fakeProm, *fakeNode)) heard {
	t.Helper()
	f, c := whole(t)
	p := newProm(t)
	p.now = f.time
	c.Prometheus, c.Rules = p.server.URL, []string{"A", ownAlert}
	var said bytes.Buffer
	c.Say = &said
	plant(p, f)
	if err := play(c); err != nil {
		t.Fatal(err)
	}
	h := heard{prom: p, said: said.String()}
	file, err := record.ReadAlerts(filepath.Join(c.Dir, "alerts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	h.readings = file.Lines
	cluster, err := record.ReadCluster(filepath.Join(c.Dir, "cluster.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	h.cluster = cluster
	for _, line := range cluster.Lines {
		switch l := line.(type) {
		case record.Request:
			if l.Name != keep && h.from == 0 {
				h.from = l.Start
			}
		case record.Step:
			if l.What == record.StepAPIServer {
				h.to = l.Start
			}
		case record.Round:
			h.end = l.End
		}
	}
	return h
}

// covered is what internal/noticed asks of the file: from the first request of the row to the last
// round no silence of more than 45 seconds.
func (h heard) covered(t *testing.T) {
	t.Helper()
	previous := h.from
	for _, r := range h.readings {
		if r.T >= h.from {
			if r.T-previous > 45_000_000 {
				t.Errorf("no reading for %s before %d", time.Duration(r.T-previous)*time.Microsecond, r.T-epoch)
			}
			previous = r.T
		}
	}
	if h.end-previous > 45_000_000 {
		t.Errorf("no reading at the end: %d us", h.end-previous)
	}
}

func (h heard) noData() (bad []int64) {
	for _, r := range h.readings {
		if !r.Data {
			bad = append(bad, r.T)
		}
	}
	return bad
}

func own(r record.Reading) bool {
	return slices.ContainsFunc(r.Alerts, func(a record.Alert) bool { return a.Name == ownAlert && a.State == "firing" })
}

// Prometheus has keep and our rule only after a scrape and an evaluation. The row waits for both,
// and then for its quiet: its first request comes after that.
func TestTheRowWaitsForOurRule(t *testing.T) {
	const late = 50_000_000
	h := hear(t, func(p *fakeProm, began int64) { p.ruleFrom = began + late })
	h.covered(t)
	if h.from < epoch+late+rowQuiet.Microseconds() {
		t.Errorf("the row began at %d", h.from-epoch)
	}
	for _, r := range h.readings {
		if r.T >= h.from {
			if r.T-h.from > 45_000_000 || !r.Data || !own(r) {
				t.Errorf("the first reading of the row is %d after it began, data %v", r.T-h.from, r.Data)
			}
			break
		}
	}
}

// The wait is not a hole in the rounds: the judge answers no question of a run with more than 30
// seconds without one.
func TestTheJudgeCanJudgeARunThatHadToWait(t *testing.T) {
	h := hear(t, func(p *fakeProm, began int64) { p.ruleFrom = began + 60_000_000 })
	row, err := rows.ClusterByNumber(4)
	if err != nil {
		t.Fatal(err)
	}
	var writes []cluster.Write
	for _, line := range h.cluster.Lines {
		if q, ok := line.(record.Request); ok {
			writes = append(writes, cluster.Write{Resource: q.Resource, Name: q.Name, Version: q.Version, Asked: q.Start, Confirmed: q.End})
		}
	}
	for i, step := range cluster.Judge(h.cluster, writes, row).Steps {
		for _, r := range []questions.Result{step.Confirmed, step.Runs, step.Agrees} {
			if r.Verdict != questions.Yes {
				t.Errorf("step %d: %+v", i+1, r)
			}
		}
	}
}

// Without one of the two the row does not begin: the run ends and says what was missing.
func TestARunWithoutOurRuleOrKeep(t *testing.T) {
	for says, plant := range map[string]func(*fakeProm){
		"no sample of keep; our rule does not fire": func(p *fakeProm) { p.otherJob = true },
		"after 3m0s: our rule does not fire":        func(p *fakeProm) { p.noRules = true },
		"after 3m0s: no sample of keep":             func(p *fakeProm) { p.noKeep = true },
		"503":                                       func(p *fakeProm) { p.refuse = "/api/v1/query ALERTS{" },
	} {
		f, c := whole(t)
		p := newProm(t)
		p.now = f.time
		c.Prometheus = p.server.URL
		plant(p)
		// A wait that never ends has to fail here and not at the time limit of the test.
		c.Sleep = noEnd(f.sleep)
		err := play(c)
		if err == nil || !strings.Contains(err.Error(), "waiting for Prometheus") || !strings.Contains(err.Error(), says) {
			t.Errorf("error %v, want %q in it", err, says)
		}
		if n := count(f.log(), "api POST configmaps"); n != 0 {
			t.Errorf("%s: the row began", says)
		}
		if f.time() < epoch+180_000_000 {
			t.Errorf("%s: given up after %d", says, f.time()-epoch)
		}
		if _, err := record.ReadAlerts(filepath.Join(c.Dir, "alerts.jsonl")); err == nil {
			t.Errorf("%s: the file has its end line", says)
		}
	}
}

// With a clock that only a sleep moves, a round begins at the very moment the wait is over. That
// round is the last one.
func TestTheWaitIsOverAtItsLimitAndNotAfter(t *testing.T) {
	f, c := whole(t)
	p := newProm(t)
	p.now, p.noRules = f.time, true
	c.Prometheus = p.server.URL
	var slept time.Duration
	now := int64(epoch)
	c.Now = func() int64 { return now }
	c.Sleep = noEnd(func(ctx context.Context, d time.Duration) error {
		slept, now = slept+d, now+d.Microseconds()
		return f.sleep(ctx, d)
	})
	if err := play(c); err == nil || !strings.Contains(err.Error(), "after 3m0s") {
		t.Errorf("error %v", err)
	}
	if slept != ruleLimit {
		t.Errorf("waited %s, want %s", slept, ruleLimit)
	}
}

// The last round of the wait counts: when it finds both, the row begins.
func TestWhatTheLastRoundOfTheWaitFindsCounts(t *testing.T) {
	f, c := whole(t)
	p := newProm(t)
	p.now, p.noRules = f.time, true
	c.Prometheus = p.server.URL
	var slept time.Duration
	now, asked := int64(epoch), 0
	c.Now = func() int64 {
		// Only a sleep moves this clock. A client that no longer sleeps would wait for it for ever.
		if asked++; asked > 2000 {
			now += time.Second.Microseconds()
		}
		return now
	}
	enough := errors.New("the wait is behind us")
	c.Sleep = noEnd(func(ctx context.Context, d time.Duration) error {
		if slept >= ruleLimit {
			return enough // the first sleep after the wait
		}
		slept, now = slept+d, now+d.Microseconds()
		p.noRules = slept < ruleLimit
		return f.sleep(ctx, d)
	})
	if err := play(c); !errors.Is(err, enough) {
		t.Errorf("error %v", err)
	}
}

// Between two questions less than settle apart there is no new time to read.
func TestNoTimeToReadIsNotAsked(t *testing.T) {
	p := newProm(t)
	c := &Client{config: Config{Prometheus: p.server.URL, Now: func() int64 { return t0 + settle.Microseconds() }},
		prom: promClient(), promTimeout: time.Second, askedTo: t0}
	if err := c.readAlerts(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(p.asked) != 0 {
		t.Errorf("asked %q", p.asked)
	}
}

// noEnd makes a wait that never ends fail here, and not at the time limit of the test. A run that
// waits the whole 3 minutes sleeps 36 times.
func noEnd(sleep func(context.Context, time.Duration) error) func(context.Context, time.Duration) error {
	slept := 0
	return func(ctx context.Context, d time.Duration) error {
		if slept++; slept > 200 {
			return errors.New("the wait goes on after 200 rounds")
		}
		return sleep(ctx, d)
	}
}

// While our stop of the API server lasts, the node cannot renew its Lease. That is not asked.
func TestTheLeaseIsNotAskedAroundOurStop(t *testing.T) {
	var node *fakeNode
	h := hearWith(t, func(p *fakeProm, f *fakeNode) {
		node, f.life.away = f, 3*time.Minute
		p.frozen = func(at int64) (int64, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			back := f.life.readyAt
			since := back - f.life.away.Microseconds()
			return since, back != 0 && at > since && at < back+30_000_000
		}
	})
	if node.life.readyAt == 0 || len(h.noData()) != 0 {
		t.Errorf("without data %v; %s", h.noData(), h.said)
	}
}

func TestAGoodRunHasDataAllTheTime(t *testing.T) {
	h := hear(t, nil)
	h.covered(t)
	if len(h.noData()) != 0 || len(h.readings) < 20 {
		t.Errorf("%d readings, without data %v; %s", len(h.readings), h.noData(), h.said)
	}
	for _, r := range h.readings {
		if !own(r) {
			t.Errorf("our rule is not in the reading at %d", r.T-epoch)
		}
	}
	// One line for each step of healing, and no more.
	if n := strings.Count(h.said, "\n"); n != 3 || strings.Count(h.said, "all with data") != 3 {
		t.Errorf("the log: %q", h.said)
	}
}

// Each plant of the issue that is the client's.
func TestWhatIsPlanted(t *testing.T) {
	minutes := func(from, to int) span { return span{epoch + int64(from)*60_000_000, epoch + int64(to)*60_000_000} }
	all := func(t *testing.T, h heard) {
		if len(h.noData()) != len(h.readings) {
			t.Errorf("%d of %d readings without data", len(h.noData()), len(h.readings))
		}
	}
	// some: exactly the readings of about that time have no data.
	some := func(s span) func(*testing.T, heard) {
		return func(t *testing.T, h heard) {
			for _, r := range h.readings {
				inside := r.T > s.from+60_000_000 && r.T <= s.to
				outside := r.T < s.from-60_000_000 || r.T > s.to+90_000_000
				if inside && r.Data || outside && !r.Data {
					t.Errorf("at %d data is %v", r.T-epoch, r.Data)
				}
			}
			if len(h.noData()) == 0 {
				t.Error("every reading has data")
			}
		}
	}
	for name, c := range map[string]struct {
		plant func(p *fakeProm, began int64)
		check func(*testing.T, heard)
		says  string
	}{
		"the kubelet never read": {func(p *fakeProm, _ int64) { p.unread = "node:10250" }, func(t *testing.T, h heard) {
			// Not asked around our stops, so those after the first stop may have data.
			for _, r := range h.readings {
				if r.T <= h.to && r.Data {
					t.Errorf("at %d there is data", r.T-epoch)
				}
			}
		}, "no sample of up of the kubelet"},
		"the kubelet silent for two minutes": {func(p *fakeProm, _ int64) {
			p.silent = map[string]span{"node:10250": minutes(7, 9)}
		}, some(minutes(7, 9)), "samples of up of the kubelet"},
		"kube-state-metrics stopped for a minute": {func(p *fakeProm, _ int64) {
			p.ksmDown = span{epoch + 300_000_000, epoch + 360_000_000}
		}, some(minutes(5, 6)), "samples of keep"},
		"Prometheus paused for two minutes": {func(p *fakeProm, _ int64) { p.paused = minutes(7, 9) }, func(t *testing.T, h heard) {
			// The evaluations that it missed take the whole time since the last question, and what
			// comes after it. The first time was asked before.
			for _, r := range h.readings {
				if at := r.T - epoch; at <= 200_000_000 && !r.Data || at > 420_000_000 && r.Data {
					t.Errorf("at %d data is %v", at, r.Data)
				}
			}
		}, "evaluations were missed"},
		"the Lease stands still": {func(p *fakeProm, _ int64) { p.leaseOld = minutes(7, 9) }, some(minutes(7, 9)), "the Lease is more than 60s old"},
		"no sample at the end":   {func(p *fakeProm, _ int64) { p.ksmDown = minutes(12, 60) }, some(minutes(12, 60)), "samples of keep"},
		"a question refused":     {func(p *fakeProm, _ int64) { p.refuse = "ALERTS[" }, all, "the alerts"},
		"the rules refused":      {func(p *fakeProm, _ int64) { p.refuse = "/api/v1/rules" }, all, "the rules"},
		"the counters refused":   {func(p *fakeProm, _ int64) { p.refuse = "/metrics" }, all, "the counters"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each plant has a node and a Prometheus of its own
			h := hear(t, c.plant)
			h.covered(t)
			if c.check != nil {
				c.check(t, h)
			}
			if !strings.Contains(h.said, c.says) {
				t.Errorf("the log: %q, want %q in it", h.said, c.says)
			}
		})
	}
}

// threeTimes asks at 305, 605 and 905 seconds after t0 about a Prometheus that has one sample of the
// alert A, at 303, and shows it from 308 on. first are its counters at t0. It gives the readings and
// the lines of the log.
func threeTimes(t *testing.T, first *counts, failed func(now int64) int) ([]record.Reading, []string) {
	t.Helper()
	now := t0
	p := newProm(t)
	p.now = func() int64 { return now }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/metrics":
			fmt.Fprintf(w, "prometheus_rule_evaluation_failures_total %d\nprometheus_rule_group_iterations_missed_total 0\n", failed(now))
		case strings.HasPrefix(r.URL.Query().Get("query"), "ALERTS[") && now >= sec(308):
			answer := httptest.NewRecorder()
			p.serve(answer, r)
			one := fmt.Sprintf(`"result":[{"metric":{"alertname":"A","alertstate":"firing"},"values":[[%d,"1"]]},`, sec(303)/1_000_000)
			io.WriteString(w, strings.Replace(answer.Body.String(), `"result":[`, one, 1))
		default:
			p.serve(w, r)
		}
	}))
	t.Cleanup(server.Close)
	path := filepath.Join(t.TempDir(), "alerts.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out, err := record.NewWriter(file, record.AlertsFile, record.Run{ID: "r1", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	c := &Client{config: Config{Prometheus: server.URL, Say: &said, Alerts: out, Rules: []string{"A", ownAlert},
		Now: func() int64 { return now }}, prom: promClient(), promTimeout: time.Second, askedTo: t0, counted: [2]*counts{first, first}}
	for _, now = range []int64{sec(305), sec(605), sec(905)} {
		if err := c.readAlerts(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if err := out.End(); err != nil {
		t.Fatal(err)
	}
	all, err := record.ReadAlerts(path)
	if err != nil {
		t.Fatal(err)
	}
	return all.Lines, strings.Split(strings.TrimSpace(said.String()), "\n")
}

// An alert that fires once, just before a question, when its sample is still on its way.
func TestAnAlertBetweenTwoQuestionsIsNotLost(t *testing.T) {
	all, said := threeTimes(t, &counts{}, func(int64) int { return 0 })
	if strings.Count(strings.Join(said, "\n"), "all with data") != 3 {
		t.Errorf("the log: %q", said)
	}
	var seen []int64
	for _, r := range all {
		if slices.ContainsFunc(r.Alerts, func(a record.Alert) bool { return a.Name == "A" }) {
			seen = append(seen, (r.T-t0)/1_000_000)
		}
	}
	if !slices.Equal(seen, []int64{330}) {
		t.Errorf("A is in the readings at %v, want only 330", seen)
	}
}

// The counters are read after the end of a time. What they count may have failed in that time or at
// the start of the next, and no later.
func TestAFailureTakesTheDataOfItsTimeAndOfTheNext(t *testing.T) {
	for name, c := range map[string]struct {
		first *counts
		at    int64
		want  []string // in the line of each time
	}{
		"in the first time":                      {&counts{}, sec(100), []string{"evaluations failed", "evaluations failed", "all with data"}},
		"after its end, before they are read":    {&counts{}, sec(303), []string{"evaluations failed", "evaluations failed", "all with data"}},
		"in the second time":                     {&counts{}, sec(400), []string{"all with data", "evaluations failed", "evaluations failed"}},
		"the same, and no counters at the start": {nil, sec(303), []string{"not read at both ends", "not read at both ends", "all with data"}},
		"none, and no counters at the start":     {nil, sec(9999), []string{"not read at both ends", "not read at both ends", "all with data"}},
	} {
		_, said := threeTimes(t, c.first, func(now int64) int {
			if now > c.at {
				return 1
			}
			return 0
		})
		for i, want := range c.want {
			if len(said) != 3 || !strings.Contains(said[i], want) {
				t.Errorf("%s: time %d: want %q in %q", name, i+1, want, said)
			}
		}
	}
}
