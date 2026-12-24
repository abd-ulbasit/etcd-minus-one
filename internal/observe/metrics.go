package observe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Metrics reads /metrics now and then every 30 seconds, and writes the series that changed, until ctx
// is cancelled. It returns at the first read that fails: stop it before a restart and call it again
// after. One Client runs one Metrics at a time.
func (c *Client) Metrics(ctx context.Context) error {
	tick := time.NewTicker(c.every)
	defer tick.Stop()
	for {
		if err := c.scrape(ctx); err != nil {
			if ctx.Err() != nil && errors.Is(err, context.Canceled) {
				return nil
			}
			return fmt.Errorf("reading /metrics: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func (c *Client) scrape(ctx context.Context) error {
	r, err := c.ask(ctx, http.MethodGet, "/metrics", nil)
	if err != nil {
		return err
	}
	series, err := parseMetrics(r.body)
	if err != nil {
		// As in spoil: a read that is silently missing would look like a counter that did not grow.
		return errors.Join(err, c.config.Metrics.Add(record.Metric{}))
	}
	for _, m := range series {
		// Buckets were most of a run folder. The judge reads only names that end in _total or
		// _count, and finds an alert on buckets through the _count of the same histogram, which
		// grows whenever a bucket does.
		if strings.HasSuffix(m.Name, "_bucket") {
			continue
		}
		key := m.Name + "{" + m.Labels
		if last, seen := c.series[key]; seen && last == m.Value {
			continue
		}
		m.T = r.end
		if err := c.config.Metrics.Add(m); err != nil {
			return err
		}
		c.series[key] = m.Value
	}
	return nil
}

// parseMetrics reads the Prometheus text format. The results have no time.
func parseMetrics(data []byte) ([]record.Metric, error) {
	var series []record.Metric
	seen := map[string]bool{}
	for number, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m, err := parseSeries(line)
		if err == nil && seen[m.Name+"{"+m.Labels] {
			err = errors.New("the series is there twice")
		}
		if err != nil {
			return nil, fmt.Errorf("line %d %q: %w", number+1, line, err)
		}
		seen[m.Name+"{"+m.Labels] = true
		series = append(series, m)
	}
	if len(series) == 0 {
		return nil, errors.New("no series in the answer")
	}
	return series, nil
}

// parseSeries reads "name{labels} value" with an optional timestamp, which we drop.
func parseSeries(line string) (record.Metric, error) {
	end := strings.IndexAny(line, "{ ")
	if end <= 0 {
		return record.Metric{}, errors.New("no name and value")
	}
	m, rest := record.Metric{Name: line[:end]}, line[end:]
	if rest[0] == '{' {
		var err error
		if m.Labels, rest, err = parseLabels(rest[1:]); err != nil {
			return m, err
		}
	}
	fields := strings.Fields(rest)
	if !strings.HasPrefix(rest, " ") || len(fields) < 1 || len(fields) > 2 {
		return m, errors.New("no value after the name")
	}
	if len(fields) == 2 {
		if _, err := strconv.ParseInt(fields[1], 10, 64); err != nil {
			return m, fmt.Errorf("the timestamp: %w", err)
		}
	}
	if _, err := strconv.ParseFloat(fields[0], 64); err != nil {
		return m, fmt.Errorf("the value: %w", err)
	}
	m.Value = fields[0]
	return m, nil
}

// parseLabels reads what follows "{". It returns the labels sorted, their values
// escaped as they were printed but with addresses hidden, and what follows "}".
func parseLabels(s string) (labels, rest string, err error) {
	var all []string
	for !strings.HasPrefix(s, "}") {
		equals := strings.Index(s, `="`)
		if equals <= 0 {
			return "", "", errors.New(`a label is not name="value"`)
		}
		end := equals + 2
		for end < len(s) && s[end] != '"' {
			if s[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(s) {
			return "", "", errors.New("a label value does not end")
		}
		all = append(all, address.ReplaceAllString(s[:end+1], "ADDRESS"))
		s = s[end+1:]
		if strings.HasPrefix(s, ",") {
			s = s[1:]
		} else if !strings.HasPrefix(s, "}") {
			return "", "", errors.New("no , or } after a label")
		}
	}
	slices.SortFunc(all, func(a, b string) int { return strings.Compare(labelName(a), labelName(b)) })
	return strings.Join(all, ","), s[1:], nil
}

func labelName(label string) string {
	name, _, _ := strings.Cut(label, "=")
	return name
}
