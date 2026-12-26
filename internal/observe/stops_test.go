package observe

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Whatever goes wrong, the run stops at once and says why.
func TestWhatStopsARun(t *testing.T) {
	// long would take an hour, so a run that goes on after a failure does not come back in time.
	long := short
	long.Wait, long.Dense = time.Hour, time.Hour
	fail := func(on string, from int) func(*cluster) {
		return func(c *cluster) {
			c.fault = func(what string, before int, w http.ResponseWriter, _ *http.Request) bool {
				if what != on || before < from {
					return false
				}
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
		}
	}
	endWatch := func(number int) func(*cluster) {
		return func(c *cluster) {
			c.fault = func(what string, before int, w http.ResponseWriter, _ *http.Request) bool {
				return what == "WATCH" && before == number-1 // the answer ends at once
			}
		}
	}
	// afterDelete fails a request of this kind that follows the delete, after skip good ones: the list
	// right after the delete, or what the second client asks.
	afterDelete := func(on string, skip int) func(*cluster) {
		return func(c *cluster) {
			c.fault = func(what string, _ int, w http.ResponseWriter, _ *http.Request) bool {
				seen := c.seen()
				deleted := slices.Index(seen, "DELETE ghost")
				if what != on || deleted < 0 || count(seen[deleted:], on) != skip+1 {
					return false
				}
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
		}
	}
	// Watch 3 goes on although the server was restarted.
	watchThreeStays := func(c *cluster) {
		c.fault = func(what string, before int, w http.ResponseWriter, r *http.Request) bool {
			if what != "WATCH" || before != 1 {
				return false
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return true
		}
	}
	cases := map[string]struct {
		schedule Schedule
		spoil    func(*cluster)
		command  string // "" for the good one
		says     string
	}{
		"the first metrics read":       {long, fail("METRICS", 0), "", "reading /metrics"},
		"a later metrics read":         {long, fail("METRICS", 2), "", "reading /metrics"},
		"a create":                     {long, fail("POST ghost", 0), "", "create ghost"},
		"the first list":               {long, fail("LIST", 0), "", "list"},
		"the first watch":              {long, fail("WATCH", 0), "", "watch from version"},
		"the watch ends early":         {long, endWatch(1), "", "watch 1 ended"},
		"a get before the delete":      {long, fail("GET keep", 2), "", "get keep"},
		"the delete":                   {long, fail("DELETE ghost", 0), "", "delete ghost"},
		"the update":                   {long, fail("PATCH keep", 0), "", "update keep"},
		"the list after the delete":    {long, afterDelete("LIST", 0), "", "list"},
		"the second client's get":      {long, afterDelete("GET ghost", 0), "", "second client: get ghost"},
		"the second client's list":     {long, afterDelete("LIST", 1), "", "second client: list"},
		"the second client's watch":    {long, fail("WATCH", 1), "", "second client: watch from version"},
		"watch 3 ends early":           {long, endWatch(2), "", "watch 3 ended"},
		"watch 3 never ends":           {impatient(short), watchThreeStays, "", "watch 3 did not end"},
		"the restart command":          {short, nil, "exit 3", `restart command "exit 3": exit status 3`},
		"a restart command that hangs": {limited(short), nil, "exec sleep 60", "restart command"},
		"a watch that never ends":      {impatient(short), nil, "true", "watch 1 did not end"},
		"the list after the restart":   {short, failAfterRestart("LIST"), "", "list"},
		"the second watch":             {short, fail("WATCH", 2), "", "watch from version"},
		"the second watch ends early":  {afterAnHour(short), endWatch(3), "", "watch 2 ended"},
		"metrics after the restart":    {short, failAfterRestart("METRICS"), "", "reading /metrics"},
	}
	for name, cs := range cases {
		t.Run(name, func(t *testing.T) {
			c := newCluster(t)
			c.every = 10 * time.Millisecond
			if cs.spoil != nil {
				cs.spoil(c)
			}
			command := cs.command
			if command == "" {
				command = c.restartCommand()
			}
			done := make(chan error, 1)
			go func() { done <- c.Run(context.Background(), cs.schedule, Work{RestartCommand: command}) }()
			err := wait(t, done)
			if err == nil || !strings.Contains(err.Error(), cs.says) {
				t.Errorf("error %v, want %q in it", err, cs.says)
			}
		})
	}
}

func count(all []string, one string) int {
	return len(all) - len(slices.DeleteFunc(slices.Clone(all), func(s string) bool { return s == one }))
}

func limited(s Schedule) Schedule {
	s.RestartLimit = 100 * time.Millisecond
	return s
}

func impatient(s Schedule) Schedule {
	s.CloseLimit = 100 * time.Millisecond
	return s
}

func afterAnHour(s Schedule) Schedule {
	s.After = time.Hour
	return s
}

func failAfterRestart(on string) func(*cluster) {
	return func(c *cluster) {
		c.fault = func(what string, _ int, w http.ResponseWriter, _ *http.Request) bool {
			if what != on || !c.exists("up") {
				return false
			}
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
	}
}

// The steps can all go well while /metrics or a watch fails as they end.
func TestAFailureAfterTheLastStepStillCounts(t *testing.T) {
	ctx, fail := context.WithCancelCause(context.Background())
	r := &run{fail: fail, stopMetrics: func() { fail(errors.New("late failure")) }}
	if err := r.finish(ctx, nil); err == nil || err.Error() != "late failure" {
		t.Errorf("error %v", err)
	}
}

// SIGTERM cancels the context, at any step.
func TestACancelledRunIsAnError(t *testing.T) {
	long := short
	long.Wait = time.Hour
	c := newCluster(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, long, Work{RestartCommand: c.restartCommand()}) }()
	awaitText(t, c.obsPath, `"op":"update"`)
	cancel()
	if err := wait(t, done); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Errorf("error %v", err)
	}
}
