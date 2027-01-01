package clusterrun

// metrics.jsonl: the counters of the API server, read between two rounds about every 30 seconds,
// before and after the restart of the API server, before that of the kubelet, and at the end.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
)

const scrapeEvery = 30 * time.Second

func (c *Client) scrapeIfDue(ctx context.Context) {
	if c.config.Now()-c.scraped >= scrapeEvery.Microseconds() {
		c.scrape(ctx)
	}
}

// scrape writes the series that changed. A read that fails does not end the run: it is due again
// after the next round, and a good one later shows the same counters.
func (c *Client) scrape(ctx context.Context) error {
	c.scraped, c.metricsFailed = c.config.Now(), nil
	if err := c.readMetrics(ctx); err != nil {
		c.scraped, c.metricsFailed = 0, fmt.Errorf("reading /metrics: %s", observe.ErrorText(err))
	}
	return c.metricsFailed
}

func (c *Client) readMetrics(ctx context.Context) error {
	body, err := c.ask(ctx, http.MethodGet, "/metrics", nil)
	if err != nil {
		return err
	}
	at := c.config.Now()
	series, err := observe.ParseMetrics(body)
	if err != nil {
		return err
	}
	for _, m := range series {
		// As in internal/observe: nothing reads the buckets, and they are most of the file.
		key := m.Name + "{" + m.Labels
		if last, seen := c.series[key]; strings.HasSuffix(m.Name, "_bucket") || seen && last == m.Value {
			continue
		}
		m.T = at
		if err := c.config.Metrics.Add(m); err != nil {
			return err
		}
		c.series[key] = m.Value
	}
	return nil
}
