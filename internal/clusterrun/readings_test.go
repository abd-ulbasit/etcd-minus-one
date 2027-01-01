package clusterrun

// The readings that come out of answers written by hand.

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const t0 = int64(epoch)

func sec(s int) int64 { return t0 + int64(s)*1_000_000 }

// every30 are samples at first, first+30, ... up to last, in seconds after t0.
func every30(first, last int, keep func(int) bool, value func(int) string) []sample {
	var all []sample
	for s := first; s <= last; s += 30 {
		if keep == nil || keep(s) {
			v := "1"
			if value != nil {
				v = value(s)
			}
			all = append(all, sample{t: sec(s), value: v})
		}
	}
	return all
}

// renewed is a Lease that was renewed that many seconds before each sample.
func renewed(age int) func(int) string {
	return func(s int) string { return strconv.FormatInt(sec(s-age)/1_000_000, 10) }
}

// read is the series up of one target, with the value that value gives, or 1.
func read(job, instance string, keep func(int) bool, value func(int) string) series {
	return series{labels: map[string]string{"job": job, "instance": instance}, samples: every30(-50, 300, keep, value)}
}

var ownSeries = map[string]string{"alertname": ownAlert, "alertstate": "firing", "pod": "keep"}

// good is a time of 300 seconds with nothing wrong in it.
func good() (answers, window) {
	a := answers{
		alerts: []series{{labels: ownSeries, samples: every30(-55, 300, nil, nil)}},
		keep:   []series{{samples: every30(-50, 300, nil, nil)}},
		lease:  []series{{samples: every30(-50, 300, nil, renewed(5))}},
		up: []series{read("kube-state-metrics", "ksm:8080", nil, nil), read("kube-state-metrics", "ksm:8081", nil, nil),
			read("kubelet", "node:10250", nil, nil)},
		groups: []ruleGroup{{Interval: 30, LastEvaluation: time.UnixMicro(sec(275)),
			Rules: []rule{{Name: "A", Health: "ok"}, {Name: ownAlert, Health: "ok"}}}},
		before: &counts{}, now: &counts{},
	}
	return a, window{from: t0, to: sec(300), want: []string{ownAlert, "A"}}
}

// without returns the seconds of the readings that have no data.
func without(all []record.Reading) []int {
	var bad []int
	for _, r := range all {
		if !r.Data {
			bad = append(bad, int((r.T-t0)/1_000_000))
		}
	}
	return bad
}

// zero is the value of up while a target is not read, from and to in seconds.
func zero(from, to int) func(int) string {
	return func(s int) string {
		if s >= from && s <= to {
			return "0"
		}
		return "1"
	}
}

func TestAGoodTimeHasDataInEveryReading(t *testing.T) {
	a, w := good()
	got, why := readings(a, w)
	if len(why) != 0 || len(without(got)) != 0 {
		t.Fatalf("without data %v, because %q", without(got), why)
	}
	var times []int64
	for i, r := range got {
		times = append(times, r.T)
		want := record.AlertList{{Name: ownAlert, State: "firing", Object: `{pod="keep"}`}}
		if !reflect.DeepEqual(r.Alerts, want) {
			t.Errorf("reading %d: %+v", i, r.Alerts)
		}
	}
	if len(times) != 10 || times[0] != sec(30) || times[9] != sec(300) {
		t.Errorf("readings at %v", times)
	}
}

func TestTheLastReadingIsAtTheEnd(t *testing.T) {
	for to, want := range map[int][]int64{70: {sec(30), sec(60), sec(70)}, 10: {sec(10)}, 60: {sec(30), sec(60)}} {
		if got := readingTimes(t0, sec(to)); !reflect.DeepEqual(got, want) {
			t.Errorf("to %d: %v", to, got)
		}
	}
	if got := readingTimes(t0, t0); len(got) != 0 {
		t.Errorf("no time, %v", got)
	}
}

func between(from, to int) func(int) bool { return func(s int) bool { return s < from || s > to } }

// Each case spoils one thing, and says which readings lose their data and what the log says.
func TestWhatTakesTheData(t *testing.T) {
	all := []int{30, 60, 90, 120, 150, 180, 210, 240, 270, 300}
	leaseAge := func(from, to, age int) func(int) string {
		return func(s int) string {
			if s >= from && s <= to {
				return renewed(age)(s)
			}
			return renewed(5)(s)
		}
	}
	for name, c := range map[string]struct {
		spoil func(*answers, *window)
		bad   []int
		says  string
	}{
		"one sample of keep lost": {func(a *answers, _ *window) {
			a.keep[0].samples = every30(-50, 300, between(100, 100), nil)
		}, []int{90, 120, 150}, "samples of keep more than 45s apart"},
		"one sample of our rule lost": {func(a *answers, _ *window) {
			a.alerts[0].samples = every30(-55, 300, between(95, 95), nil)
		}, []int{90, 120, 150}, "samples of our rule more than 45s apart"},
		"one sample of the Lease lost": {func(a *answers, _ *window) {
			a.lease[0].samples = every30(-50, 300, between(100, 100), renewed(5))
		}, []int{90, 120, 150}, "samples of the Lease more than 45s apart"},
		"no sample of keep in the first two minutes": {func(a *answers, _ *window) {
			a.keep[0].samples = every30(130, 300, nil, nil)
		}, []int{30, 60, 90, 120, 150}, "samples of keep"},
		"no sample in the last two minutes": {func(a *answers, _ *window) {
			a.keep[0].samples = every30(-50, 180, nil, nil)
		}, []int{180, 210, 240, 270, 300}, "samples of keep"},
		"a hole that began before the time": {func(a *answers, _ *window) {
			a.keep[0].samples = append([]sample{{t: sec(-40)}}, every30(20, 300, nil, nil)...)
		}, []int{30}, "samples of keep"},
		"no sample of keep at all": {func(a *answers, _ *window) { a.keep = nil }, all, "no sample of keep"},
		"our rule never fires, only waits": {func(a *answers, _ *window) {
			a.alerts[0].labels = map[string]string{"alertname": ownAlert, "alertstate": "pending"}
		}, all, "no sample of our rule"},
		"the Lease stands still": {func(a *answers, _ *window) {
			a.lease[0].samples = every30(-50, 300, nil, leaseAge(100, 150, 61))
		}, []int{120, 150}, "the Lease is more than 60s old"},
		"a Lease of 60 s is not too old": {func(a *answers, _ *window) {
			a.lease[0].samples = every30(-50, 300, nil, renewed(60))
		}, nil, ""},
		"old from the start of a stop until 60 s after its end": {func(a *answers, w *window) {
			a.lease[0].samples = every30(-50, 300, nil, leaseAge(100, 190, 100))
			w.stops = []stop{{start: sec(100), end: sec(130)}}
		}, nil, ""},
		"old before a stop": {func(a *answers, w *window) {
			a.lease[0].samples = every30(-50, 300, nil, leaseAge(70, 190, 100))
			w.stops = []stop{{start: sec(101), end: sec(130)}}
		}, []int{90, 120}, "the Lease is more than 60s old"},
		"old more than 60 s after a stop": {func(a *answers, w *window) {
			a.lease[0].samples = every30(-50, 300, nil, leaseAge(100, 220, 100))
			w.stops = []stop{{start: sec(100), end: sec(129)}}
		}, []int{210, 240}, "the Lease is more than 60s old"},
		"a Lease that is no time": {func(a *answers, _ *window) {
			a.lease[0].samples = every30(-50, 300, nil, func(int) string { return "NaN" })
		}, all, "the Lease"},
		"a Lease that is no number": {func(a *answers, _ *window) {
			a.lease[0].samples = every30(-50, 300, nil, func(int) string { return "x" })
		}, all, "the Lease"},
		"the kubelet never read, with little time outside a stop": {func(a *answers, w *window) {
			a.up = a.up[:2]
			w.stops = []stop{{start: sec(30), end: sec(210), kubelet: true}}
		}, []int{30, 300}, "no sample of up of the kubelet"},
		"the kubelet never read": {func(a *answers, _ *window) { a.up = a.up[:2] }, all, "no sample of up of the kubelet"},
		"port 8081 never read": {func(a *answers, _ *window) {
			a.up[1] = read("kube-state-metrics", "ksm:8081", nil, func(int) string { return "0" })
		}, all, "no sample of up of kube-state-metrics, port 8081"},
		"port 8080 not there": {func(a *answers, _ *window) { a.up = a.up[1:] }, all, "port 8080"},
		"port 8081 silent": {func(a *answers, _ *window) {
			a.up[1] = read("kube-state-metrics", "ksm:8081", between(100, 220), nil)
		}, []int{90, 120, 150, 180, 210, 240, 270}, "samples of up of kube-state-metrics, port 8081"},
		"the kubelet silent for two minutes": {func(a *answers, _ *window) {
			a.up[2] = read("kubelet", "node:10250", nil, zero(100, 220))
		}, []int{90, 120, 150, 180, 210, 240, 270}, "samples of up of the kubelet"},
		"the kubelet silent around our stop of it": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, zero(100, 190))
			w.stops = []stop{{start: sec(100), end: sec(130), kubelet: true}}
		}, nil, ""},
		"the kubelet silent around our stop of the API server": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, zero(100, 190))
			w.stops = []stop{{start: sec(100), end: sec(130)}}
		}, nil, ""},
		"the kubelet silent long after our stop": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, zero(100, 260))
			w.stops = []stop{{start: sec(100), end: sec(130), kubelet: true}}
		}, []int{210, 240, 270, 300}, "samples of up of the kubelet"},
		"the kubelet silent long before our stop": {func(a *answers, w *window) {
			a.up[2] = read("kubelet", "node:10250", nil, zero(40, 190))
			w.stops = []stop{{start: sec(160), end: sec(170), kubelet: true}}
		}, []int{30, 60, 90, 120, 150, 180}, "samples of up of the kubelet"},
		"kube-state-metrics is not excused by a stop": {func(a *answers, w *window) {
			a.up[0] = read("kube-state-metrics", "ksm:8080", nil, zero(100, 190))
			w.stops = []stop{{start: sec(100), end: sec(190)}}
		}, []int{90, 120, 150, 180, 210, 240}, "port 8080"},
		"a stop of the kubelet does not excuse the Lease": {func(a *answers, w *window) {
			a.lease[0].samples = every30(-50, 300, nil, leaseAge(100, 150, 100))
			w.stops = []stop{{start: sec(100), end: sec(150), kubelet: true}}
		}, []int{120, 150}, "the Lease is more than 60s old"},
		"keep comes twice": {func(a *answers, _ *window) {
			a.keep = append(a.keep, series{samples: every30(-49, 300, nil, nil)})
		}, all, "2 series of keep, want one"},
		"our rule comes twice": {func(a *answers, _ *window) {
			a.alerts = append(a.alerts, series{labels: map[string]string{"alertname": ownAlert, "alertstate": "firing",
				"instance": "x"}, samples: every30(-55, 300, nil, nil)})
		}, all, "2 series of our rule, want one"},
		"a question failed":            {func(a *answers, _ *window) { a.failed = []string{"the rules: timeout"} }, all, "the rules: timeout"},
		"no rules loaded":              {func(a *answers, _ *window) { a.groups = nil }, all, "rules loaded: 0, want 2"},
		"another rule in place of one": {func(a *answers, _ *window) { a.groups[0].Rules[0].Name = "B" }, all, "rules loaded are not those"},
		"a rule not ok":                {func(a *answers, _ *window) { a.groups[0].Rules[0].Health = "err" }, all, "1 rules are not ok"},
		"a group that stands still at the end": {func(a *answers, _ *window) {
			a.groups[0].LastEvaluation = time.UnixMicro(sec(270))
		}, all, "not evaluated in the last 30s"},
		"no sample from a minute before the time until 34 s after it": {func(a *answers, _ *window) {
			a.keep[0].samples = every30(34, 300, nil, nil)
		}, []int{30, 60}, "samples of keep"},
		"another interval":         {func(a *answers, _ *window) { a.groups[0].Interval = 300 }, all, "every 300s"},
		"an evaluation failed":     {func(a *answers, _ *window) { a.now = &counts{failed: 1} }, all, "evaluations failed"},
		"an evaluation missed":     {func(a *answers, _ *window) { a.now = &counts{missed: 2} }, all, "evaluations were missed"},
		"the counters began again": {func(a *answers, _ *window) { a.before = &counts{missed: 2} }, all, "evaluations were missed"},
		"no counters before":       {func(a *answers, _ *window) { a.before = nil }, all, "counters"},
		"no counters now":          {func(a *answers, _ *window) { a.now = nil }, all, "counters"},
	} {
		t.Run(name, func(t *testing.T) {
			a, w := good()
			c.spoil(&a, &w)
			got, why := readings(a, w)
			if !reflect.DeepEqual(without(got), c.bad) {
				t.Errorf("without data %v, want %v (%q)", without(got), c.bad, why)
			}
			if said := strings.Join(why, "; "); (c.says == "") != (said == "") || !strings.Contains(said, c.says) {
				t.Errorf("says %q, want %q in it", said, c.says)
			}
		})
	}
}

// What a question that failed would have said is not known: nothing else is said about it.
func TestAFailedQuestionIsTheOnlyReason(t *testing.T) {
	a, w := good()
	a.keep, a.groups, a.now, a.failed = nil, nil, nil, []string{"the rules: timeout"}
	got, why := readings(a, w)
	if len(without(got)) != len(got) || !reflect.DeepEqual(why, []string{"the rules: timeout"}) {
		t.Errorf("without data %v, because %q", without(got), why)
	}
}

func TestTheAlertsOfAReading(t *testing.T) {
	a, w := good()
	at := func(s ...int) []sample {
		var all []sample
		for _, x := range s {
			all = append(all, sample{t: sec(x), value: "1"})
		}
		return all
	}
	a.alerts = append(a.alerts,
		series{labels: map[string]string{"alertname": "A", "alertstate": "pending", "pod": "p", "namespace": "default"}, samples: at(30, 61)},
		series{labels: map[string]string{"alertname": "A", "alertstate": "firing"}, samples: at(0, 90, 90)})
	got, _ := readings(a, w)
	named := func(i int) []record.Alert {
		var all []record.Alert
		for _, x := range got[i].Alerts {
			if x.Name == "A" {
				all = append(all, x)
			}
		}
		return all
	}
	pending := record.Alert{Name: "A", State: "pending", Object: `{namespace="default",pod="p"}`}
	// A reading has the samples after the one before, up to its own time.
	for i, want := range [][]record.Alert{{pending}, nil, {{Name: "A", State: "firing", Object: "{}"}, pending}} {
		if !reflect.DeepEqual(named(i), want) {
			t.Errorf("reading %d: %+v, want %+v", i, named(i), want)
		}
	}
}

// Labels that would fall together if they were only joined.
func TestTwoObjectsDoNotFallTogether(t *testing.T) {
	seen := map[string]int{}
	for i, labels := range []map[string]string{
		{"a": "1", "b": "2"},
		{"a": `1",b="2`},
		{"a": `1,b=2`},
		{"a": "1"},
		{"b": "1"},
		{"namespace": "x", "pod": "y/z"},
		{"namespace": "x/y", "pod": "z"},
		{},
	} {
		o := object(labels)
		if j, ok := seen[o]; ok || o == "" {
			t.Errorf("%d and %d are both %q", i, j, o)
		}
		seen[o] = i
	}
	// A real series of ALERTS has __name__ too.
	if o := object(map[string]string{"__name__": "ALERTS", "alertname": "A", "alertstate": "firing"}); o != "{}" {
		t.Errorf("the name of the series, of the alert and the state are no part of the object: %q", o)
	}
}
