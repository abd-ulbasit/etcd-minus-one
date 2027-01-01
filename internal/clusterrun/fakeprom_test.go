package clusterrun

// A fake Prometheus. Its samples come every 30 seconds of the time that the question names, so it
// goes with the clock of the fake node and with the real one. Each field of it is a thing that can
// be wrong.

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type span struct{ from, to int64 } // microseconds

func (s span) has(t int64) bool { return t >= s.from && t <= s.to }

type fakeProm struct {
	server *httptest.Server

	mu    sync.Mutex
	asked []string // the queries and paths, in order
	times []string // of the questions that name one
	// time of a question without one, the instant ones.
	now func() int64

	ksmDown  span   // no sample of keep and of the Lease, our rule goes on
	paused   span   // no sample at all, and no rule is evaluated
	leaseOld span   // the Lease stands still
	ruleFrom int64  // our rule does not fire before this time
	noKeep   bool   // no sample of keep
	noRules  bool   // the rules file is not loaded
	otherJob bool   // kube-state-metrics has another job name
	unread   string // the target that is never read, by its instance
	silent   map[string]span
	// frozen says whether the Lease stands still at a time, and since when.
	frozen func(t int64) (int64, bool)
	hang   string
	refuse string
}

var window1 = regexp.MustCompile(`\[(\d+)s\]$`)

func newProm(t *testing.T) *fakeProm {
	t.Helper()
	p := &fakeProm{now: func() int64 { return time.Now().UnixMicro() }}
	p.server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(func() { p.server.CloseClientConnections(); p.server.Close() })
	return p
}

func (p *fakeProm) serve(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	what := r.URL.Path + " " + query
	p.mu.Lock()
	p.asked = append(p.asked, what)
	if at := r.URL.Query().Get("time"); at != "" {
		p.times = append(p.times, at)
	}
	hang, refuse := p.hang != "" && strings.Contains(what, p.hang), p.refuse != "" && strings.Contains(what, p.refuse)
	p.mu.Unlock()
	if hang {
		<-r.Context().Done()
		return
	}
	if refuse {
		w.WriteHeader(503)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch r.URL.Path {
	case "/metrics":
		missed := 0
		if p.paused.from != 0 && p.now() > p.paused.to {
			missed = 4
		}
		if p.noRules {
			return
		}
		fmt.Fprintf(w, "prometheus_rule_evaluation_failures_total{rule_group=\"g\"} 0\n"+
			"prometheus_rule_group_iterations_missed_total{rule_group=\"g\"} %d\n", missed)
	case "/api/v1/rules":
		last := time.UnixMicro((p.now()-3_000_000)/30_000_000*30_000_000 + 3_000_000).UTC().Format(time.RFC3339Nano)
		groups := `[{"name":"em1","interval":30,"lastEvaluation":"` + last + `","rules":[{"name":"EtcdMinusOneKeepExists","health":"ok"},{"name":"A","health":"ok"}]}]`
		if p.noRules {
			groups = `[]`
		}
		fmt.Fprintf(w, `{"status":"success","data":{"groups":%s}}`, groups)
	default:
		if strings.HasPrefix(query, "up[") {
			p.up(w, r, query)
			return
		}
		p.query(w, r, query)
	}
}

// query answers a range selector, or the question about our rule.
func (p *fakeProm) query(w http.ResponseWriter, r *http.Request, query string) {
	to := p.now()
	if s := r.URL.Query().Get("time"); s != "" {
		seconds, _ := strconv.ParseFloat(s, 64)
		to = int64(math.Round(seconds*1e3)) * 1000
	}
	match := window1.FindStringSubmatch(query)
	if match == nil {
		result, rule := "", strings.HasPrefix(query, "ALERTS")
		if !p.otherJob && (rule && !p.noRules && to >= p.ruleFrom || !rule && !p.noKeep) {
			result = `{"metric":{},"value":[1,"1"]}`
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[%s]}}`, result)
		return
	}
	seconds, ok := rangeOf(w, match[1])
	if !ok {
		return
	}
	values := func(phase int64, ksm bool, value func(int64) string) string {
		var all []string
		const step = 30_000_000
		for t := (to-int64(seconds)*1_000_000)/step*step + phase; t <= to; t += step {
			gone := p.paused.has(t) || ksm && p.ksmDown.has(t)
			if t > to-int64(seconds)*1_000_000 && !gone {
				all = append(all, fmt.Sprintf(`[%d.%03d,%q]`, t/1_000_000, t%1_000_000/1000, value(t)))
			}
		}
		return strings.Join(all, ",")
	}
	one := func(int64) string { return "1" }
	metric, v := "", ""
	switch {
	case p.noRules && strings.HasPrefix(query, "ALERTS"), p.otherJob:
	case strings.HasPrefix(query, "ALERTS"):
		metric, v = `"alertname":"EtcdMinusOneKeepExists","alertstate":"firing","pod":"keep"`, values(3_000_000, false, one)
	case strings.HasPrefix(query, `kube_pod_created{job="kube-state-metrics",namespace="default",pod="keep"}`):
		metric, v = `"pod":"keep"`, values(7_000_000, true, one)
	case strings.HasPrefix(query, `kube_lease_renew_time{namespace="kube-node-lease"}`):
		metric, v = `"lease":"node"`, values(7_000_000, true, func(t int64) string {
			if p.leaseOld.has(t) {
				t = p.leaseOld.from
			}
			if p.frozen != nil {
				if since, ok := p.frozen(t); ok {
					t = since
				}
			}
			return strconv.FormatInt(t/1_000_000-5, 10)
		})
	}
	result := ""
	if v != "" {
		result = fmt.Sprintf(`{"metric":{%s},"values":[%s]}`, metric, v)
	}
	fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`, result)
}

// up answers for the three targets: 1 when one was read and 0 when not.
func (p *fakeProm) up(w http.ResponseWriter, r *http.Request, query string) {
	to := p.now()
	if s := r.URL.Query().Get("time"); s != "" {
		seconds, _ := strconv.ParseFloat(s, 64)
		to = int64(math.Round(seconds*1e3)) * 1000
	}
	seconds, ok := rangeOf(w, window1.FindStringSubmatch(query)[1])
	if !ok {
		return
	}
	var all []string
	for _, target := range [][2]string{{"kube-state-metrics", "ksm:8080"}, {"kube-state-metrics", "ksm:8081"}, {"kubelet", "node:10250"}} {
		var values []string
		const step = 30_000_000
		for t := (to-int64(seconds)*1_000_000)/step*step + 11_000_000; t <= to; t += step {
			if t <= to-int64(seconds)*1_000_000 || p.paused.has(t) {
				continue
			}
			value := "1"
			if p.unread == target[1] || p.silent[target[1]].has(t) || target[0] == "kube-state-metrics" && p.ksmDown.has(t) {
				value = "0"
			}
			if p.frozen != nil && target[0] == "kubelet" {
				if _, away := p.frozen(t); away {
					value = "0"
				}
			}
			values = append(values, fmt.Sprintf(`[%d.%03d,%q]`, t/1_000_000, t%1_000_000/1000, value))
		}
		all = append(all, fmt.Sprintf(`{"metric":{"job":%q,"instance":%q},"values":[%s]}`, target[0], target[1],
			strings.Join(values, ",")))
	}
	fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`, strings.Join(all, ","))
}

// rangeOf reads how many seconds a question wants. More than an hour is more than a run.
func rangeOf(w http.ResponseWriter, text string) (int, bool) {
	seconds, err := strconv.Atoi(text)
	if err != nil || seconds < 0 || seconds > 3600 {
		w.WriteHeader(400)
		return 0, false
	}
	return seconds, true
}
