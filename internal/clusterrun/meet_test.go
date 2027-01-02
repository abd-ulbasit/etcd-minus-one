package clusterrun

// The steps of the rows and the questions to Prometheus together: every row reads its alerts, and
// a row without Prometheus stops before it does anything.

import (
	"context"
	"io"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// stopping makes each call of etcd.sh last 50 seconds. Until 20 seconds after it the node cannot
// renew its Lease and the kubelet gives Prometheus an error.
func stopping(t *testing.T, f *fakeNode, config *Config) {
	p := newProm(t)
	p.now, config.Prometheus = f.time, p.server.URL
	var stops [][2]int64
	p.frozen = func(at int64) (int64, bool) {
		for _, s := range stops {
			if at > s[0] && at < s[1]+20_000_000 {
				return s[0], true
			}
		}
		return 0, false
	}
	run := config.Execute
	config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
		if name != "bash" {
			return run(ctx, out, said, name, args...)
		}
		from := f.time()
		f.sleep(ctx, 50*time.Second)
		stops = append(stops, [2]int64{from, f.time()})
		return nil
	}
}

// Every reading has data, and they go without a hole from before the row's first request to the
// end. In row 7 that holds only if its stops of etcd are told to the readings.
func TestEveryRowReadsItsAlerts(t *testing.T) {
	for name, c := range map[string]struct {
		row     int
		variant string
	}{"row 1": {row: 1}, "row 4": {row: 4}, "row 5": {row: 5}, "row 7, break": {7, Break},
		"row 7, twin": {7, Twin}, "row 7, clean": {7, Clean}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each row has a node and a Prometheus of its own
			_, _, p := playRowWith(t, c.row, func(f *fakeNode, _ *controller, config *Config) {
				config.Variant, config.EtcdScript = c.variant, "etcd.sh"
				stopping(t, f, config)
			})
			file, err := record.ReadAlerts(filepath.Join(p.dir, "alerts.jsonl"))
			if err != nil || len(file.Lines) == 0 {
				t.Fatalf("%d readings, error %v", len(file.Lines), err)
			}
			// keep is the first request, and the row's own come after it.
			before := file.Lines[0].T - readingEvery.Microseconds()
			if before > p.requests[1].Start {
				t.Errorf("the alerts are read from %d, and the row began at %d", before, p.requests[1].Start)
			}
			for i, r := range file.Lines {
				if !r.Data {
					t.Errorf("the reading at %d has no data", r.T)
				}
				if i > 0 && r.T-file.Lines[i-1].T > readingEvery.Microseconds() {
					t.Errorf("no reading between %d and %d", file.Lines[i-1].T, r.T)
				}
			}
			last, end := file.Lines[len(file.Lines)-1].T, p.rounds[len(p.rounds)-1].Start
			if last < end-settle.Microseconds() {
				t.Errorf("the last reading at %d, the last round at %d", last, end)
			}
		})
	}
}

// The alerts are told of a stop of etcd as the file has it. A longer one would hide a real hole.
func TestTheAlertsAreToldOfEachStop(t *testing.T) {
	f, c := restarting(t)
	f.addPod(ghost)
	run := c.config.Execute
	c.config.Execute = func(ctx context.Context, out, said io.Writer, name string, args ...string) error {
		if name != "bash" {
			return run(ctx, out, said, name, args...)
		}
		return f.sleep(ctx, 50*time.Second)
	}
	for _, what := range []string{record.WhatCopy, record.WhatPutBackOld} {
		if err := c.stopEtcd(context.Background(), what); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.config.Out.End(); err != nil {
		t.Fatal(err)
	}
	file, err := record.ReadCluster(f.out)
	if err != nil {
		t.Fatal(err)
	}
	var want []stop
	for _, line := range file.Lines {
		if o, ok := line.(record.Outage); ok {
			want = append(want, stop{start: o.Start, end: o.Ready})
		}
	}
	if len(want) != 2 || !slices.Equal(c.stops, want) {
		t.Errorf("the alerts are told of %+v, and the file has %+v", c.stops, want)
	}
}

// A row that never waited for Prometheus has no start of the time that is read.
func TestNoReadingsWithoutTheWait(t *testing.T) {
	_, c := restarting(t)
	if err := c.readAlerts(context.Background()); err == nil || !strings.Contains(err.Error(), "never waited") {
		t.Errorf("error %v", err)
	}
}

// Without an answer from Prometheus a run ends after the create of keep and says what it waited for.
func TestNoRowBeginsWithoutPrometheus(t *testing.T) {
	gone := httptest.NewServer(nil)
	gone.Close()
	for _, number := range []int{1, 4, 5, 7} {
		f, config := whole(t)
		config.Row, config.Variant, config.EtcdScript = rowNumber(t, number), Break, "etcd.sh"
		config.Prometheus = gone.URL
		control(f)
		err := play(config)
		if err == nil || !strings.Contains(err.Error(), "waiting for Prometheus: after 3m0s: ") ||
			!strings.Contains(err.Error(), "connection refused") {
			t.Errorf("row %d: error %v", number, err)
		}
		log := strings.Join(f.log(), "\n")
		if n := strings.Count(log, "api POST "); n != 1 || strings.Contains(log, "bash ") {
			t.Errorf("row %d went on without Prometheus: %d creates", number, n)
		}
	}
}
