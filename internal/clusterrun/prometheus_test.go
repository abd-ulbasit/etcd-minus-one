package clusterrun

// The questions, and the reader of their answers.

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestAQuestionThatTimesOut(t *testing.T) {
	p := newProm(t)
	p.hang = "kube_lease"
	client := &Client{config: Config{Prometheus: p.server.URL, Say: io.Discard}, prom: promClient(), promTimeout: 100 * time.Millisecond}
	began := time.Now()
	a := client.askPrometheus(context.Background(), window{from: t0, to: sec(60)})
	if len(a.failed) != 1 || !strings.Contains(a.failed[0], "the Lease") || !strings.Contains(a.failed[0], "deadline") {
		t.Errorf("failed: %q", a.failed)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
	if askTimeout != 10*time.Second {
		t.Errorf("a question gets %s", askTimeout)
	}
}

// The samples are asked for with their times, from a minute before the time that is read: a hole
// that began before it is else not seen.
func TestWhatIsAsked(t *testing.T) {
	p := newProm(t)
	client := &Client{config: Config{Prometheus: p.server.URL}, prom: promClient(), promTimeout: time.Second}
	if a := client.askPrometheus(context.Background(), window{from: t0, to: sec(90) + 500_000}); len(a.failed) != 0 {
		t.Fatalf("failed: %q", a.failed)
	}
	want := []string{
		"/api/v1/query ALERTS[151s]",
		`/api/v1/query kube_pod_created{job="kube-state-metrics",namespace="default",pod="keep"}[151s]`,
		`/api/v1/query kube_lease_renew_time{namespace="kube-node-lease"}[151s]`,
		"/api/v1/query up[151s]",
		"/api/v1/rules ", "/metrics ",
	}
	if !slices.Equal(p.asked, want) {
		t.Errorf("asked %q", p.asked)
	}
	// Up to the end of the time that is read, to the millisecond.
	if !slices.Equal(p.times, []string{"1798797690.500", "1798797690.500", "1798797690.500", "1798797690.500"}) {
		t.Errorf("asked about %q", p.times)
	}
}

// Without a Prometheus and the names of its rules there is no client: no run goes on without them.
func TestNoClientWithoutPrometheus(t *testing.T) {
	_, good := whole(t)
	for says, spoil := range map[string]func(*Config){
		`address of Prometheus is ""`:         func(c *Config) { c.Prometheus = "" },
		`address of Prometheus is "prom:90"`:  func(c *Config) { c.Prometheus = "prom:90" },
		`address of Prometheus is "http://"`:  func(c *Config) { c.Prometheus = "http://" },
		`address of Prometheus is "https://p`: func(c *Config) { c.Prometheus = "https://p:9090" },
		"no names of the rules":               func(c *Config) { c.Rules = nil },
	} {
		config := good
		spoil(&config)
		if _, err := New(config); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("error %v, want %q in it", err, says)
		}
	}
}

// All questions of one time have one limit together. With one each, a Prometheus that hangs would
// leave a minute without a round before a stop of ours, and the judge allows 30 seconds: 20 are for
// the questions. The clock is that of synctest, so the time is exact.
func TestAPrometheusThatHangsIsGivenUpInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &Client{config: Config{Prometheus: "http://prom"}, promTimeout: askTimeout,
			prom: &http.Client{Transport: hanging{}}}
		began := time.Now()
		a := client.askPrometheus(context.Background(), window{from: t0, to: sec(60)})
		if took := time.Since(began); took > 20*time.Second || len(a.failed) != 6 {
			t.Errorf("it took %s, failed: %q", took, a.failed)
		}
	})
}

// hanging answers no request: it waits until the client gives up.
type hanging struct{}

func (hanging) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// A success with a warning may lack a part.
func TestAnAnswerWithAWarningIsNone(t *testing.T) {
	body := `{"status":"success","warnings":["a part is missing"],"data":{"resultType":"matrix","result":[]}}`
	if _, err := readMatrix([]byte(body)); err == nil || !strings.Contains(err.Error(), "a part is missing") {
		t.Errorf("error %v", err)
	}
}

func TestAnswersThatAreNone(t *testing.T) {
	for says, body := range map[string]string{
		"invalid character":   `nonsense`,
		`status "error"`:      `{"status":"error","error":"bad"}`,
		`a "vector"`:          `{"status":"success","data":{"resultType":"vector","result":[]}}`,
		"no result":           `{"status":"success","data":{"resultType":"matrix"}}`,
		"sample":              `{"status":"success","data":{"resultType":"matrix","result":[{"values":[["x","1"]]}]}}`,
		"time of a sample":    `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[-1,"1"]]}]}}`,
		"value of a sample":   `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1,2]]}]}}`,
		"more than two parts": `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1,"2",3]]}]}}`,
	} {
		if _, err := readMatrix([]byte(body)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: error %v, want %q in it", body, err, says)
		}
	}
	for _, metric := range []string{`{"alertstate":"firing"}`, `{"alertname":"A","alertstate":"inactive"}`} {
		body := `{"status":"success","data":{"resultType":"matrix","result":[{"metric":` + metric + `,"values":[[1,"1"]]}]}}`
		if _, err := readAlertSeries([]byte(body)); err == nil {
			t.Errorf("%s is read as an alert", metric)
		}
	}
	for _, body := range []string{`nonsense`, `{"status":"error"}`, `{"status":"success","data":{}}`} {
		if _, err := readRules([]byte(body)); err == nil {
			t.Errorf("%s is read as rules", body)
		}
	}
	for _, body := range []string{"", "prometheus_rule_evaluation_failures_total 0\n",
		"prometheus_rule_evaluation_failures_total x\nprometheus_rule_group_iterations_missed_total 0\n", "{"} {
		if _, err := readCounts([]byte(body)); err == nil {
			t.Errorf("%q is read as counters", body)
		}
	}
	c, err := readCounts([]byte("prometheus_rule_evaluation_failures_total{g=\"a\"} 1\n" +
		"prometheus_rule_evaluation_failures_total{g=\"b\"} 2\nprometheus_rule_group_iterations_missed_total{g=\"a\"} 4\n"))
	if err != nil || c != (counts{failed: 3, missed: 4}) {
		t.Errorf("%+v, %v", c, err)
	}
}

func FuzzReadPrometheus(f *testing.F) {
	f.Add([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"alertname":"A","alertstate":"firing"},"values":[[1798797600.5,"1"]]}]}}`))
	f.Add([]byte(`{"status":"success","data":{"groups":[{"name":"g","interval":30,"rules":[{"name":"A","health":"ok"}]}]}}`))
	f.Add([]byte("prometheus_rule_evaluation_failures_total 0\nprometheus_rule_group_iterations_missed_total 0\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		readRules(data)
		readCounts(data)
		all, err := readAlertSeries(data)
		if err != nil {
			return
		}
		got, _ := readings(answers{alerts: all}, window{from: t0, to: sec(60)})
		for _, r := range got {
			for _, a := range r.Alerts {
				if r.Data || a.Name == "" || a.Object == "" || a.State != "firing" && a.State != "pending" {
					t.Fatalf("%q gave %+v", data, r)
				}
			}
		}
	})
}
