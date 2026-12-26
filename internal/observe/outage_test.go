package observe

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// impatience is the limit of a wait in the tests in which what is waited for never comes.
const impatience = 200 * time.Millisecond

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// answersAt are the answers asked at or after t, in the order of the file.
func answersAt(o record.Observation, t int64) []record.Answer {
	return slices.DeleteFunc(o.Answers(), func(a record.Answer) bool { return a.Start < t })
}

// Each stop has its line, and after it the pair that succeeded, and nothing else in between.
func TestTheOutagesOfRowSeven(t *testing.T) {
	for variant, verbs := range map[string][]string{
		"break": {"copy", "put-back old"}, "twin": {"copy", "put-back now"}, "clean": nil,
	} {
		t.Run(variant, func(t *testing.T) {
			t.Parallel()
			c, o, err := playRow(t, 7, variant, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := shape(c.seen()); !slices.Equal(got, rowSeven(variant)) {
				t.Errorf("the server saw\n%q, want\n%q", got, rowSeven(variant))
			}
			calls, _ := os.ReadFile(filepath.Join(c.dir, "calls"))
			if got := strings.FieldsFunc(string(calls), func(r rune) bool { return r == '\n' }); !slices.Equal(got, verbs) {
				t.Errorf("lab/etcd.sh was asked %q, want %q", got, verbs)
			}
			checkAgainstTheJudge(t, o, 7, variant)
			for _, outage := range o.Outages() {
				checkOutage(t, c, o, outage)
			}
		})
	}
}

func checkOutage(t *testing.T, c *cluster, o record.Observation, outage record.Outage) {
	t.Helper()
	// The fake server notes these while the fake lab/etcd.sh runs: the outage surrounds the script,
	// and /metrics is read all through it.
	inside := func(at int64) bool { return outage.Start <= at && at <= outage.Ready }
	if !slices.ContainsFunc(c.scraped, inside) {
		t.Errorf("%+v: /metrics was not read between its start and ready while lab/etcd.sh ran: %v", outage, c.scraped)
	}
	if outage.Failed != 2 || outage.Ready < outage.Start {
		t.Errorf("%+v, want 2 failed tries", outage)
	}
	during := slices.DeleteFunc(answersAt(o, outage.Start), func(a record.Answer) bool { return a.Start >= outage.Ready })
	if len(during) != 0 {
		t.Errorf("asked during the outage: %+v", during)
	}
	pair := answersAt(o, outage.Ready)
	if len(pair) < 2 || pair[0].Start != outage.Ready || pair[0].Name != Ghost || pair[1].How != record.HowList ||
		pair[0].Round != 0 || pair[1].Round != 0 || !pair[0].OK || !pair[1].OK {
		t.Fatalf("after %+v came %+v", outage, pair[:min(2, len(pair))])
	}
}

// The create comes after watch 1 was told of the fifth update, and after a quiet time from then. The
// fake server is slow to send that event, so a client that does not wait creates before it.
func TestRowSevenWaitsForTheFifthUpdate(t *testing.T) {
	c, o, err := playRow(t, 7, "break", func(c *cluster) { c.slow = "w6" })
	if err != nil {
		t.Fatal(err)
	}
	var keeps []record.Write
	var create record.Write
	for _, w := range o.Writes() {
		switch {
		case w.Name == Ghost:
			create = w
		case w.Op == record.OpUpdate:
			keeps = append(keeps, w)
		}
	}
	for _, w := range o.Watches() {
		if w.Watch == 1 && w.Name == Keep && w.Version == keeps[4].Version {
			if d := time.Duration(create.Start-w.T) * time.Microsecond; d < short.Quiet {
				t.Errorf("created %s after watch 1 was told of the fifth update, want %s or more", d, short.Quiet)
			}
			return
		}
	}
	t.Errorf("watch 1 was never told of the fifth update: %v", shape(c.seen()))
}

func TestWhatStopsRowSeven(t *testing.T) {
	// The restart is an hour away, so that only the end of the watch can end these runs, however late
	// the client learns of it.
	dropAt := func(stop int) func(*cluster) {
		return func(c *cluster) { c.dropAt, c.plays.Wait, c.plays.Dense = stop, time.Hour, time.Hour }
	}
	untold := func(c *cluster) { c.tells, c.plays.ToldLimit = false, impatience }
	cases := map[string]struct {
		spoil func(*cluster)
		says  string
	}{
		"watch 1 ends at the copy":     {dropAt(1), "watch 1 ended"},
		"watch 1 ends at the put back": {dropAt(2), "watch 1 ended"},
		"watch 1 is never told":        {untold, "was not told"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := playRow(t, 7, "break", cs.spoil)
			if err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("error %v, want %q in it", err, cs.says)
			}
		})
	}
}

// The limit holds for the tries too. The script takes part of it, and how much is the machine's to
// say, so the limit is doubled until the script has ended inside it and the tries were reached.
func TestTheServerNeverComesBack(t *testing.T) {
	for limit := impatience; limit <= 32*impatience; limit *= 2 {
		c := newCluster(t)
		c.tells, c.dead = true, true
		s := c.plays
		s.OutageLimit = limit
		work := Work{Row: 7, Variant: "break", RestartCommand: c.restartCommand(), EtcdCommand: c.etcdCommand(t)}
		done := make(chan error, 1)
		go func() { done <- c.Run(context.Background(), s, work) }()
		err := wait(t, done)
		if err != nil && strings.Contains(err.Error(), `etcd command "copy"`) {
			continue // the limit ended the script itself
		}
		for _, says := range []string{"no get and list succeeded", "asking after the copy"} {
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("error %v, want %q in it", err, says)
			}
		}
		return
	}
	t.Error("the script never ended inside the limit, so nothing was tried")
}

// Failed requests are asked again only as long as the context lasts. No clock: the server ends the
// context at the second failed request.
func TestTheTriesEndWithTheirContext(t *testing.T) {
	c := newCluster(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.fault = func(_ string, before int, w http.ResponseWriter, _ *http.Request) bool {
		if before == 1 {
			cancel()
		}
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	r := &run{client: c.Client, schedule: short}
	done := make(chan error, 1)
	go func() {
		_, _, _, err := r.tryUntilBoth(ctx)
		done <- err
	}()
	if err := wait(t, done); err == nil || len(c.seen()) < 2 {
		t.Errorf("error %v after %q, want an error after the second request", err, c.seen())
	}
}

// A script that fails or hangs ends the run. The server answers all the while, so a client that
// ignored the script would go on and write an outage that never was.
func TestAFailingEtcdScript(t *testing.T) {
	cases := map[string]struct{ command, says string }{
		"the copy fails": {"f() { return 3; }; f", `etcd command "copy": exit status 3`},
		"the put back fails": {`f() { [ "$1" != put-back ] || return 3; }; f`,
			`etcd command "put-back old": exit status 3`},
		"the script hangs": {"exec sleep 60 #", "no get and list succeeded within 200ms of the copy"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCluster(t)
			c.tells = true
			s := c.plays
			if name == "the script hangs" {
				s.OutageLimit = impatience
			}
			work := Work{Row: 7, Variant: "break", RestartCommand: c.restartCommand(), EtcdCommand: cs.command}
			done := make(chan error, 1)
			go func() { done <- c.Run(context.Background(), s, work) }()
			// wait gives up long before the script that hangs ends by itself.
			if err := wait(t, done); err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("error %v, want %q in it", err, cs.says)
			}
		})
	}
}

// In an outage a failed request is asked again. An answer of success that cannot be read is not a
// failed request: it is what the server showed, and it ends the run as it would in a round.
func TestAnAnswerThatCannotBeReadAfterAStop(t *testing.T) {
	cases := map[string]struct{ on, body, says string }{
		"a get with a field that is no mark": {"GET ghost",
			`{"kind":"ConfigMap","metadata":{"name":"ghost","resourceVersion":"2"},"data":{"x":""}}`, "no mark"},
		"a list of another kind": {"LIST", `{"kind":"ConfigMap"}`, "not a ConfigMapList"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			answered := false
			_, _, err := playRow(t, 7, "break", func(c *cluster) {
				c.trouble = nil
				c.fault = func(what string, _ int, w http.ResponseWriter, _ *http.Request) bool {
					if what != cs.on || !c.exists("calls") || answered {
						return false
					}
					answered = true // only this once: a client that asks again would get a good answer
					io.WriteString(w, cs.body)
					return true
				}
			})
			if err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("error %v, want %q in it", err, cs.says)
			}
		})
	}
}
