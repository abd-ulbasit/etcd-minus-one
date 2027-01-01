package clusterrun

// The reads of /metrics that fail.

import (
	"context"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The read just before the stop is tried again: what it counts is gone with the program.
func TestTheReadBeforeTheStopIsTriedAgain(t *testing.T) {
	f, c := restarting(t)
	f.life.failMetrics = func(read int) bool { return read == 1 }
	if _, _, err := c.restartAPIServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.metricsLost != nil {
		t.Error(c.metricsLost)
	}
}

func TestMetricsAreReadEvery30Seconds(t *testing.T) {
	f, c := restarting(t)
	var now int64 = 100_000_000
	c.config.Now = func() int64 { return now }
	c.scraped = now
	for _, passed := range []int64{29_999_999, 30_000_000} {
		now = c.scraped + passed
		c.scrapeIfDue(context.Background())
		if due := passed == 30_000_000; due != (len(f.life.reads) == 1) {
			t.Errorf("%d us after a read: %d reads", passed, len(f.life.reads))
		}
	}
}

// A series is written when it changes. Buckets are not written.
func TestWhichSeriesAreWritten(t *testing.T) {
	_, c := restarting(t)
	text := "a_bucket{le=\"1\"} 1\nb 1\nc 2\n"
	answering(c, func(*http.Request) (int, io.Reader) { return 200, strings.NewReader(text) })
	for _, then := range []string{"b 1\nc 3\n", ""} {
		if err := c.readMetrics(context.Background()); err != nil {
			t.Fatal(err)
		}
		text = then
	}
	if err := c.config.Metrics.End(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(c.config.Dir, "metrics.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// b, c, and c again.
	if n := strings.Count(string(data), `"name":`); n != 3 || strings.Contains(string(data), "a_bucket") {
		t.Errorf("%d series:\n%s", n, data)
	}
}

// The tries before the stop must not take so long that 30 seconds pass without a round.
func TestAReadOfMetricsBeforeTheStopHas5Seconds(t *testing.T) {
	f, c := restarting(t)
	var limits []time.Duration
	under := c.http.Transport
	c.http.Transport = roundTripper(func(q *http.Request) (*http.Response, error) {
		if q.URL.Path == "/metrics" && !f.exists("ended") {
			deadline, _ := q.Context().Deadline()
			limits = append(limits, time.Until(deadline))
		}
		return under.RoundTrip(q)
	})
	f.life.failMetrics = func(read int) bool { return read < 3 }
	if _, _, err := c.restartAPIServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(limits) != 3 || slices.Max(limits) > 5*time.Second || slices.Min(limits) < 4*time.Second {
		t.Errorf("the tries before the stop have %s", limits)
	}
}

// The time of a reading is when it had arrived.
func TestTheTimeOfAReadingOfMetrics(t *testing.T) {
	f, c := restarting(t)
	c.config.Now = f.time
	var answered int64
	answering(c, func(*http.Request) (int, io.Reader) {
		answered = f.time()
		return 200, strings.NewReader("a 1\n")
	})
	if err := c.readMetrics(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.config.Metrics.End(); err != nil {
		t.Fatal(err)
	}
	file, err := record.ReadMetrics(filepath.Join(c.config.Dir, "metrics.jsonl"))
	if err != nil || len(file.Lines) != 1 || file.Lines[0].T <= answered {
		t.Errorf("answered at %d: %+v, %v", answered, file, err)
	}
}
