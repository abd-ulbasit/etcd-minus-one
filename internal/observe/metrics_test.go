package observe

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const scrapeOne = `# HELP a_total help with { and "
# TYPE a_total counter
a_total{b="2",a="x \" } , y"} 1
a_total{a="z",b="2",} 5
up 1
nan_gauge NaN
stamped +Inf 1700000000000
`

func TestParseMetrics(t *testing.T) {
	got, err := parseMetrics([]byte(scrapeOne))
	if err != nil {
		t.Fatal(err)
	}
	want := []record.Metric{
		{Name: "a_total", Labels: `a="x \" } , y",b="2"`, Value: "1"},
		{Name: "a_total", Labels: `a="z",b="2"`, Value: "5"},
		{Name: "up", Value: "1"},
		{Name: "nan_gauge", Value: "NaN"},
		{Name: "stamped", Value: "+Inf"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	for _, bad := range []string{
		"a", "a ", "{x=\"1\"} 1", "a one", "a{ 1", "a{x} 1", "a{x=1} 1", "a{x=\"1} 1", "a{x=\"1\"", "a{x=\"1\\",
		"a{x=\"1\"y=\"2\"} 1", "a{x=\"1\"}1", "a 1 2 3", "a 1 soon", "a{=\"1\"} 1",
		"", "# TYPE a counter\n", "a 1\na 2", `a{x="1",y="2"} 1` + "\n" + `a{y="2",x="1"} 2`,
	} {
		if got, err := parseMetrics([]byte(bad)); err == nil {
			t.Errorf("%q was read as %+v", bad, got)
		}
	}
}

// Only what changed is written, and the reads go on until the caller stops them.
func TestMetricsWritesWhatChanged(t *testing.T) {
	var reads atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			t.Error("asked for", r.URL.Path)
		}
		switch reads.Add(1) {
		case 1:
			io.WriteString(w, "a 1\nb 1\n")
		case 2:
			io.WriteString(w, "a 2\nb 1\nc 0\n")
		default:
			cancel()
			io.WriteString(w, "a 2\nb 1\nc 0\n")
		}
	})
	f.every = time.Millisecond
	if err := f.Metrics(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.met.End(); err != nil {
		t.Fatal(err)
	}
	m, err := record.ReadMetrics(f.metPath)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	times := map[int64]bool{}
	for _, line := range m.Lines {
		got = append(got, line.Name+"="+line.Value)
		times[line.T] = true
	}
	if want := []string{"a=1", "b=1", "a=2", "c=0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if len(times) != 2 {
		t.Errorf("%d times, want one per read that changed something", len(times))
	}
}

// Two reads of one histogram, one counter and one gauge.
var histogramReads = []string{
	`h_bucket{le="1"} 1
h_bucket{le="+Inf"} 1
h_count 1
h_sum 0.5
a_total 1
g 3
`,
	`h_bucket{le="1"} 1
h_bucket{le="+Inf"} 2
h_count 2
h_sum 2.5
a_total 4
g 7
`,
}

// recorded reads the two answers as a run does and returns what is in the file.
func recorded(t *testing.T) []record.Metric {
	t.Helper()
	var reads atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		n := int(reads.Add(1))
		if n > len(histogramReads) {
			cancel()
			n = len(histogramReads)
		}
		io.WriteString(w, histogramReads[n-1])
	})
	f.every = time.Millisecond
	if err := f.Metrics(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.met.End(); err != nil {
		t.Fatal(err)
	}
	m, err := record.ReadMetrics(f.metPath)
	if err != nil {
		t.Fatal(err)
	}
	return m.Lines
}

func TestMetricsLeavesOutBuckets(t *testing.T) {
	var got []string
	for _, line := range recorded(t) {
		got = append(got, line.Name+"="+line.Value)
	}
	want := []string{"h_count=1", "h_sum=0.5", "a_total=1", "g=3", "h_count=2", "h_sum=2.5", "a_total=4", "g=7"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Leaving the buckets out must not change who noticed.
func TestSameSignalsWithAndWithoutBuckets(t *testing.T) {
	deleted := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	at := func(seconds int) int64 { return deleted.Add(time.Duration(seconds) * time.Second).UnixMicro() }
	times := []int64{at(-10), at(30)} // of the two reads, one on each side of the delete

	var all []record.Metric
	for i, read := range histogramReads {
		series, err := parseMetrics([]byte(read))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range series {
			m.T = times[i]
			all = append(all, m)
		}
	}
	// The file has the time of each read. Put the same two times in their place.
	kept := recorded(t)
	first := kept[0].T
	for i := range kept {
		if kept[i].T == first {
			kept[i].T = times[0]
		} else {
			kept[i].T = times[1]
		}
	}

	observation := record.Observation{Lines: []record.ObservationLine{
		record.Write{Start: at(0), End: at(1), Op: record.OpDelete, Name: "ghost", OK: true},
		record.Restart{Start: at(60), Ready: at(70)},
	}}
	log := "I1223 12:59:00.000000 1 a.go:1] up\nI1223 13:02:00.000000 1 a.go:1] down\n"
	signals := func(lines []record.Metric) noticed.Set {
		set, err := noticed.Signals(observation, record.Metrics{Lines: lines}, strings.NewReader(log))
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	with, without := signals(all), signals(kept)
	want := noticed.Set{{Kind: noticed.Metric, Name: "h_count"}: true, {Kind: noticed.Metric, Name: "a_total"}: true}
	if !reflect.DeepEqual(with, want) || !reflect.DeepEqual(without, want) {
		t.Errorf("with buckets %v\nwithout %v\nwant %v", with, without, want)
	}
}

func TestMetricsIsReadEvery30Seconds(t *testing.T) {
	f := newFake(t, answer(200, "a 1\n"))
	if f.every != 30*time.Second {
		t.Errorf("every %v", f.every)
	}
}

func TestAReadOfMetricsThatFailsIsReturned(t *testing.T) {
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		spoils  bool // the file can no longer be ended
	}{
		"hung up":      {hangUp, false},
		"server error": {answer(500, "no"), false},
		"unreadable":   {answer(200, "a one\n"), true},
		"empty":        {answer(200, ""), true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, c.handler)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := f.Metrics(ctx); err == nil {
				t.Error("no error")
			}
			if err := f.met.End(); (err != nil) != c.spoils {
				t.Errorf("ending the file: %v", err)
			}
		})
	}
	f := newFake(t, answer(200, "a 1\n"))
	if err := f.met.End(); err != nil {
		t.Fatal(err)
	}
	if err := f.Metrics(context.Background()); err == nil {
		t.Error("a line was lost without an error")
	}
}

// Addresses stay out of our files. The real API server puts its own in a label.
func TestParseMetricsHidesAddresses(t *testing.T) {
	got, err := parseMetrics([]byte(`r{host="127.0.0.1:6443"} 1` + "\n" + `s{cidr="10.0.0.0/24",to="[::1]:80",h="localhost:1"} 1`))
	if err != nil {
		t.Fatal(err)
	}
	want := []record.Metric{
		{Name: "r", Labels: `host="ADDRESS"`, Value: "1"},
		{Name: "s", Labels: `cidr="10.0.0.0/24",h="ADDRESS",to="ADDRESS"`, Value: "1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	// Two series that become one would overwrite each other. That must be loud.
	if _, err := parseMetrics([]byte(`r{host="127.0.0.1:1"} 1` + "\n" + `r{host="127.0.0.1:2"} 2`)); err == nil {
		t.Error("two series became one without an error")
	}
}
