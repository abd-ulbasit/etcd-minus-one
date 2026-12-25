package observe

import (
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
				checkOutage(t, o, outage)
			}
		})
	}
}

func checkOutage(t *testing.T, o record.Observation, outage record.Outage) {
	t.Helper()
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
	dead := func(c *cluster) { c.dead, c.plays.OutageLimit = true, impatience }
	untold := func(c *cluster) { c.tells, c.plays.ToldLimit = false, impatience }
	cases := map[string]struct {
		spoil func(*cluster)
		says  string
	}{
		"the server never comes back":  {dead, "no get and list succeeded"},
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
