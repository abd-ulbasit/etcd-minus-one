package observe

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The time until the restart counts from the delete. Here the second client's list takes all of it,
// so one round follows the update and the restart is next. Counted from after the second client,
// the sparse rounds would still have their time, and read a second one.
func TestTheWaitCountsFromTheDelete(t *testing.T) {
	s := short
	s.Dense, s.Wait, s.Sparse = time.Nanosecond, 2*time.Second, time.Hour
	c := newCluster(t)
	c.fault = func(what string, _ int, _ http.ResponseWriter, _ *http.Request) bool {
		seen := c.seen()
		if what == "LIST" && slices.Contains(seen, "DELETE ghost") && !slices.Contains(seen, "PATCH keep") {
			time.Sleep(s.Wait)
		}
		return false
	}
	if err := c.Run(context.Background(), s, Work{RestartCommand: c.restartCommand()}); err != nil {
		t.Fatal(err)
	}
	if _, between, _ := roundsOf(t, record.Observation{Lines: c.lines(t)}); between != 1 {
		t.Errorf("%d rounds between the delete and the restart, want 1", between)
	}
}
