package clusterrun

// The exact edges of what makes a reading have data, and what a question takes for an answer. Each
// line of the code that compares two things has a case here or beside what it tests.

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// A changed line can make a loop that never ends and fills the memory. The machine is then gone
// before the time limit of the test. So the tests of this package end at 1 GB.
func TestMain(m *testing.M) {
	go func() {
		var s runtime.MemStats
		for range time.Tick(50 * time.Millisecond) {
			if runtime.ReadMemStats(&s); s.HeapAlloc > 1<<30 {
				println("the tests of clusterrun use more than 1 GB")
				os.Exit(1)
			}
		}
	}()
	os.Exit(m.Run())
}

// at are samples at these seconds after t0.
func at(value string, seconds ...int) []sample {
	var all []sample
	for _, s := range seconds {
		all = append(all, sample{t: sec(s), value: value})
	}
	return all
}

func TestAtTheExactEdges(t *testing.T) {
	keepAt := func(seconds ...int) func(*answers, *window) {
		return func(a *answers, _ *window) { a.keep[0].samples = at("1", seconds...) }
	}
	// An old Lease in one sample, and a stop of the API server.
	old := func(second int, s stop) func(*answers, *window) {
		return func(a *answers, w *window) {
			a.lease[0].samples = append(every30(-50, 300, nil, renewed(5)), sample{t: sec(second), value: "1"})
			w.stops = []stop{s}
		}
	}
	api := stop{start: sec(100), end: sec(130)}
	for name, c := range map[string]struct {
		spoil func(*answers, *window)
		bad   []int
	}{
		"45 s between two samples is none lost": {keepAt(0, 45, 75, 105, 135, 165, 195, 225, 255, 285), nil},
		"a silence that begins at a reading":    {keepAt(0, 30, 60, 90, 120, 150, 180, 240, 270, 300), []int{210, 240}},
		"a silence that ends where a reading begins": {
			keepAt(0, 30, 60, 120, 150, 180, 210, 240, 270, 300), []int{90, 120}},
		"an old Lease in a sample at the time of a reading": {old(210, api), []int{210}},
		"old at the start of a stop":                        {old(100, api), nil},
		"old 60 s after the end of a stop":                  {old(190, api), nil},
		"45 s left beside a stop of the kubelet": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, nil)
			a.up[2].samples = at("1", 0, 30, 60, 190, 220, 250, 280)
			w.stops = []stop{{start: sec(105), end: sec(130), kubelet: true}}
		}, nil},
		"a target that only says 0 was never read": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, func(int) string { return "0" })
			w.stops = []stop{{start: sec(30), end: sec(210), kubelet: true}}
		}, []int{30, 300}},
	} {
		t.Run(name, func(t *testing.T) {
			a, w := good()
			c.spoil(&a, &w)
			if got, why := readings(a, w); !reflect.DeepEqual(without(got), c.bad) {
				t.Errorf("without data %v, want %v (%q)", without(got), c.bad, why)
			}
		})
	}
}

// answered is a Prometheus that gives this answer to anything, once the wait is over.
type answered struct {
	code int
	body string
	wait bool // until the client has given up
	cut  error
}

func (a answered) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: a.code, Body: io.NopCloser(&body{Reader: strings.NewReader(a.body), answered: a,
		ctx: r.Context()})}, nil
}

type body struct {
	*strings.Reader
	answered answered
	ctx      context.Context
}

func (b *body) Read(into []byte) (int, error) {
	if b.answered.wait {
		<-b.ctx.Done()
	}
	n, err := b.Reader.Read(into)
	if err == io.EOF && b.answered.cut != nil {
		err = b.answered.cut
	}
	return n, err
}

// An answer is one only when it came whole, in time and with 200.
func TestWhatIsNoAnswer(t *testing.T) {
	for says, a := range map[string]answered{
		"the answer is 503": {code: 503, body: "{}"},
		"deadline exceeded": {code: 200, body: "{}", wait: true},
		"unexpected EOF":    {code: 200, body: "{}", cut: io.ErrUnexpectedEOF},
	} {
		// The clock is that of synctest: a slow machine cannot turn one case into another.
		synctest.Test(t, func(t *testing.T) {
			c := &Client{config: Config{Prometheus: "http://prom"}, prom: &http.Client{Transport: a}, promTimeout: askTimeout}
			if _, err := c.promGet(context.Background(), "/x", url.Values{}); err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("error %v, want %q in it", err, says)
			}
		})
	}
}

func TestTheTimesOfSamplesThatAreRead(t *testing.T) {
	var s sample
	if err := s.UnmarshalJSON([]byte(`[0,"1"]`)); err == nil {
		t.Error("a sample at the time 0 is read")
	}
	if err := s.UnmarshalJSON([]byte(`[100000000000,"1"]`)); err != nil {
		t.Errorf("the last time that is allowed: %v", err)
	}
	// To the millisecond, as Prometheus writes it.
	if err := s.UnmarshalJSON([]byte(`[1798797690.507,"1"]`)); err != nil || s.t != 1_798_797_690_507_000 {
		t.Errorf("%d, %v", s.t, err)
	}
}

// Around a stop, what is left of a silence on one side counts when it is more than 45 s, and a
// silence that the stop does not cut stays as it is.
func TestWhatIsLeftOfASilenceBesideAStop(t *testing.T) {
	around := stop{start: sec(100), end: sec(130), kubelet: true}
	from, to := around.excused()
	const most, short = 45_000_000, 10_000_000
	silence := func(from, to int64) gap { return gap{from: from, to: to, why: "w"} }
	for name, c := range map[string]struct {
		silent, want []gap
	}{
		"ends where the stop begins": {[]gap{silence(from-short, from)}, []gap{silence(from-short, from)}},
		"begins where the stop ends": {[]gap{silence(to, to+short)}, []gap{silence(to, to+short)}},
		"45 s left before and after": {[]gap{silence(from-most, to+most)}, nil},
		"a microsecond more is left": {[]gap{silence(from-most-1, to)}, []gap{silence(from-most-1, from)}},
		"one apart, then one cut": {
			[]gap{silence(from-2*most, from-short), silence(from-short, to+2*most)},
			[]gap{silence(from-2*most, from-short), silence(to, to+2*most)}},
	} {
		if got := askedParts(c.silent, []stop{around}, true); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// Of a target that was never read every part counts, and a part of no length is none.
	silent := []gap{silence(from-short, to), silence(from, to+short)}
	want := []gap{silence(from-short, from), silence(to, to+short)}
	if got := askedParts(silent, []stop{around}, false); !slices.Equal(got, want) {
		t.Errorf("never read: %v, want %v", got, want)
	}
}

// A question that failed gives no counters, and no answer to whether there is something.
func TestWhatIsAskedAtOneMoment(t *testing.T) {
	for _, c := range []struct {
		code      int
		body      string
		there, ok bool
	}{
		{200, `{"status":"success","data":{"resultType":"vector","result":[{}]}}`, true, true},
		{200, `{"status":"success","data":{"resultType":"vector","result":[]}}`, false, true},
		{503, `{}`, false, false},
	} {
		client := &Client{config: Config{Prometheus: "http://prom"}, prom: &http.Client{Transport: answered{code: c.code,
			body: c.body}}, promTimeout: time.Second}
		there, err := client.askNow(context.Background(), "up")
		if there != c.there || (err == nil) != c.ok {
			t.Errorf("%s: %v, %v", c.body, there, err)
		}
	}
	const counters = "go_goroutines 7\nprometheus_rule_evaluation_failures_total 2\nprometheus_rule_group_iterations_missed_total 3\n"
	for code, want := range map[int]*counts{200: {failed: 2, missed: 3}, 503: nil} {
		client := &Client{config: Config{Prometheus: "http://prom"}, prom: &http.Client{Transport: answered{code: code,
			body: counters}}, promTimeout: time.Second}
		var a answers
		if got := client.askCounts(context.Background(), &a); !reflect.DeepEqual(got, want) {
			t.Errorf("%d: %v, want %v (%q)", code, got, want, a.failed)
		}
	}
}
