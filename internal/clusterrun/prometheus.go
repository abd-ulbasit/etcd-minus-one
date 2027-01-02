package clusterrun

// The questions to Prometheus, and the reader of the answers. Each is one GET with a limit of its
// own. A question that fails is written down as failed: it never reads as an answer with nothing in
// it. If it were wrong, a Prometheus that says nothing could look like one without alerts.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/observe"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// askTimeout is for one question and its whole answer.
const askTimeout = 10 * time.Second

// lookback is how far before a time its samples are asked for, so that a hole that began before it
// is seen.
const lookback = time.Minute

const (
	keepSeries  = `kube_pod_created{job="kube-state-metrics",namespace="default",pod="` + keep + `"}`
	leaseSeries = `kube_lease_renew_time{namespace="kube-node-lease"}`
	ruleFires   = `ALERTS{alertname="` + ownAlert + `",alertstate="firing"}`
)

// promClient goes straight to Prometheus: no proxy of the environment, and no redirect, which
// would be an answer to another question.
func promClient() *http.Client {
	return &http.Client{Transport: &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (c *Client) promGet(ctx context.Context, path string, params url.Values) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.promTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.config.Prometheus+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	response, err := c.prom.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err == nil {
		err = ctx.Err() // an answer that was cut when we gave up is not the whole answer
	}
	if err == nil && response.StatusCode != http.StatusOK {
		err = fmt.Errorf("the answer is %d", response.StatusCode)
	}
	return body, err
}

// ask puts one answer through its reader. What fails goes into a.failed, under what was asked.
func ask[T any](ctx context.Context, c *Client, a *answers, what, path string, params url.Values,
	read func([]byte) (T, error)) T {
	var answer T
	body, err := c.promGet(ctx, path, params)
	if err == nil {
		answer, err = read(body)
	}
	if err != nil {
		a.failed = append(a.failed, what+": "+observe.ErrorText(err))
	}
	return answer
}

// askPrometheus asks everything about the time w. It does not ask about a moment: Prometheus
// answers that with a value that may be 5 minutes old. It asks for the samples with their times.
func (c *Client) askPrometheus(ctx context.Context, w window) answers {
	// All questions together: the judge refuses a run with 30 seconds without a round.
	ctx, cancel := context.WithTimeout(ctx, 2*c.promTimeout)
	defer cancel()
	var a answers
	seconds := (w.to-w.from+999_999)/1_000_000 + int64(lookback/time.Second)
	samples := func(series string) url.Values {
		return url.Values{"query": {fmt.Sprintf("%s[%ds]", series, seconds)},
			"time": {strconv.FormatFloat(float64(w.to/1000)/1000, 'f', 3, 64)}}
	}
	const query = "/api/v1/query"
	a.alerts = ask(ctx, c, &a, "the alerts", query, samples("ALERTS"), readAlertSeries)
	a.keep = ask(ctx, c, &a, "the samples of keep", query, samples(keepSeries), readMatrix)
	a.lease = ask(ctx, c, &a, "the Lease", query, samples(leaseSeries), readMatrix)
	a.up = ask(ctx, c, &a, "the targets", query, samples("up"), readMatrix)
	a.groups = ask(ctx, c, &a, "the rules", "/api/v1/rules", nil, readRules)
	a.now = c.askCounts(ctx, &a)
	return a
}

// askCounts reads the counters of Prometheus itself. nil means that they were not read.
func (c *Client) askCounts(ctx context.Context, a *answers) *counts {
	failed := len(a.failed)
	got := ask(ctx, c, a, "the counters", "/metrics", nil, readCounts)
	if len(a.failed) != failed {
		return nil
	}
	return &got
}

// askNow asks whether the query has an answer at this moment. Only for what has just come to be:
// an older value would still be given for 5 minutes.
func (c *Client) askNow(ctx context.Context, query string) (bool, error) {
	var a answers
	found := ask(ctx, c, &a, query, "/api/v1/query", url.Values{"query": {query}}, readResult)
	if len(a.failed) != 0 {
		return false, errors.New(a.failed[0])
	}
	return len(found.Result) > 0, nil
}

type queryResult struct {
	Type   string            `json:"resultType"`
	Result []json.RawMessage `json:"result"`
}

// success takes the data out of an answer that says it is one.
func success(body []byte, data any) error {
	var answer struct {
		Status, Error string
		Warnings      []string
		Data          json.RawMessage
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return err
	}
	if answer.Status != "success" {
		return fmt.Errorf("the answer has status %q: %s", answer.Status, answer.Error)
	}
	if len(answer.Warnings) > 0 {
		return fmt.Errorf("the answer has warnings: %s", strings.Join(answer.Warnings, "; "))
	}
	return json.Unmarshal(answer.Data, data)
}

func readResult(body []byte) (queryResult, error) {
	var r queryResult
	err := success(body, &r)
	if err == nil && r.Result == nil {
		err = errors.New("the answer has no result")
	}
	return r, err
}

type series struct {
	labels  map[string]string
	samples []sample
}

// sample is one value and its time, in microseconds.
type sample struct {
	t     int64
	value string
}

// UnmarshalJSON reads [seconds, "value"].
func (s *sample) UnmarshalJSON(data []byte) error {
	var parts []any
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	if len(parts) != 2 {
		return errors.New("a sample has more than two parts, or less")
	}
	seconds, ok := parts[0].(float64)
	if !ok || seconds <= 0 || seconds > 1e11 {
		return fmt.Errorf("the time of a sample is %v", parts[0])
	}
	if s.value, ok = parts[1].(string); !ok {
		return fmt.Errorf("the value of a sample is %v", parts[1])
	}
	s.t = int64(math.Round(seconds*1000)) * 1000
	return nil
}

// readMatrix reads the answer to a question for samples.
func readMatrix(body []byte) ([]series, error) {
	r, err := readResult(body)
	if err != nil {
		return nil, err
	}
	if r.Type != "matrix" {
		return nil, fmt.Errorf("the answer is a %q, not samples", r.Type)
	}
	var all []series
	for _, raw := range r.Result {
		var one struct {
			Metric map[string]string
			Values []sample
		}
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, err
		}
		all = append(all, series{labels: one.Metric, samples: one.Values})
	}
	return all, nil
}

// readAlertSeries is readMatrix for ALERTS: each series has to be an alert.
func readAlertSeries(body []byte) ([]series, error) {
	all, err := readMatrix(body)
	for _, s := range all {
		state := s.labels["alertstate"]
		if s.labels["alertname"] == "" || state != record.AlertPending && state != record.AlertFiring {
			return nil, fmt.Errorf("a series of ALERTS has name %q and state %q", s.labels["alertname"], state)
		}
	}
	return all, err
}

type ruleGroup struct {
	Interval float64 // seconds
	Rules    []rule
	// When it was last evaluated to the end.
	LastEvaluation time.Time
}

type rule struct{ Name, Health string }

func readRules(body []byte) ([]ruleGroup, error) {
	var data struct{ Groups []ruleGroup }
	err := success(body, &data)
	if err == nil && data.Groups == nil {
		err = errors.New("the answer has no groups")
	}
	return data.Groups, err
}

// counts are the sums over all groups of rules of what Prometheus failed to do.
type counts struct{ failed, missed float64 }

func readCounts(body []byte) (counts, error) {
	var c counts
	all, err := observe.ParseMetrics(body)
	if err != nil {
		return c, err
	}
	into := map[string]*float64{"prometheus_rule_evaluation_failures_total": &c.failed,
		"prometheus_rule_group_iterations_missed_total": &c.missed}
	seen := map[string]bool{}
	for _, m := range all {
		sum, ok := into[m.Name]
		if !ok {
			continue
		}
		value, err := strconv.ParseFloat(m.Value, 64)
		if err != nil {
			return c, fmt.Errorf("reading %s: %w", m.Name, err)
		}
		*sum, seen[m.Name] = *sum+value, true
	}
	if len(seen) != len(into) {
		return c, errors.New("a counter of the rules is not there")
	}
	return c, nil
}
