package clusterrun

// From the answers of Prometheus to the readings of alerts.jsonl. Nothing here asks anything: the
// same answers give the same readings. It exists to say for each reading whether there was data. If
// it were wrong, a time in which nothing was measured could read as a time without alerts.

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// ownAlert is our rule that is true all the time, as lab/cluster/rules.yaml names it.
	ownAlert = "EtcdMinusOneKeepExists"
	// readingEvery is how far two readings are apart. Rules are evaluated as often.
	readingEvery = 30 * time.Second
	ruleInterval = float64(readingEvery / time.Second)
	// sampleGap: samples come every 30 seconds, so more than this means one is lost.
	sampleGap = 45 * time.Second
	// leaseAge is how old the node's Lease may be. The node renews it every 10 seconds.
	leaseAge = time.Minute
	// afterStop is how long after a stop of ours the Lease and the kubelet are still not asked about.
	afterStop = time.Minute
)

// answers are what Prometheus said about one time.
type answers struct {
	alerts, keep, lease []series
	up                  []series
	groups              []ruleGroup
	before, now         *counts  // at the start of the time and at its end; nil if not read
	failed              []string // the questions that failed, and why
}

// window is the time that is read, and what the client knows about it itself.
type window struct {
	from, to int64
	want     []string // the names of the rules that have to be loaded
	stops    []stop   // of etcd, the API server and the kubelet, by us
}

// stop is one of our stops. kubelet says that it was the kubelet, and not etcd or the API server.
type stop struct {
	start, end int64
	kubelet    bool
}

// readings gives a reading every 30 seconds of the time, and each reason why one has no data.
func readings(a answers, w window) ([]record.Reading, []string) {
	// A question that failed leaves answers empty. What they would show as missing is no reason.
	whole := slices.Clone(a.failed)
	var silent []gap
	if len(a.failed) == 0 {
		whole, silent = wholeProblems(a, w), gaps(a, w)
	}
	why := slices.Clone(whole)
	var all []record.Reading
	for _, t := range readingTimes(w.from, w.to) {
		begin := t - readingEvery.Microseconds()
		data := len(whole) == 0
		for _, g := range silent {
			// A gap is open at both ends, a reading has the time after begin up to t.
			if g.from < t && g.to > begin {
				data = false
				why = append(why, g.why)
			}
		}
		all = append(all, record.Reading{T: t, Data: data, Alerts: alertsIn(a.alerts, begin, t)})
	}
	slices.Sort(why)
	return all, slices.Compact(why)
}

// readingTimes are from+30s, from+60s and so on, and the end.
func readingTimes(from, to int64) []int64 {
	var all []int64
	for t := from + readingEvery.Microseconds(); t < to; t += readingEvery.Microseconds() {
		all = append(all, t)
	}
	if to > from {
		all = append(all, to)
	}
	return all
}

// wholeProblems are those that take the data from every reading of the time.
func wholeProblems(a answers, w window) []string {
	var why []string
	// With two of them we could not say which one was measured.
	for _, one := range []struct {
		what string
		all  []series
	}{{"keep", a.keep}, {"our rule", firing(a.alerts)}} {
		if len(one.all) > 1 {
			why = append(why, fmt.Sprintf("%d series of %s, want one", len(one.all), one.what))
		}
	}
	why = append(why, ruleProblems(a.groups, w)...)
	if a.before == nil || a.now == nil {
		return append(why, "the counters of the rules were not read at both ends of the time")
	}
	// Any other number: also a smaller one, which says that Prometheus started again.
	if a.now.failed != a.before.failed {
		why = append(why, "evaluations failed")
	}
	if a.now.missed != a.before.missed {
		why = append(why, "evaluations were missed")
	}
	return why
}

func ruleProblems(groups []ruleGroup, w window) []string {
	var why, names []string
	notOK := 0
	for _, g := range groups {
		if g.Interval != ruleInterval {
			why = append(why, fmt.Sprintf("a group of rules is evaluated every %vs", g.Interval))
		}
		// Our rule is in a group of its own, and a group that stands still counts as missed only when it
		// goes on. Without this its alerts could be missing at the end of the time.
		if g.LastEvaluation.UnixMicro() <= w.to-readingEvery.Microseconds() {
			why = append(why, "a group of rules was not evaluated in the last 30s")
		}
		for _, r := range g.Rules {
			names = append(names, r.Name)
			if r.Health != "ok" {
				notOK++
			}
		}
	}
	if notOK > 0 {
		why = append(why, fmt.Sprintf("%d rules are not ok", notOK))
	}
	slices.Sort(names)
	wanted := slices.Sorted(slices.Values(w.want))
	switch {
	case len(names) != len(wanted):
		why = append(why, fmt.Sprintf("rules loaded: %d, want %d", len(names), len(wanted)))
	case !slices.Equal(names, wanted):
		why = append(why, "the rules loaded are not those of the file")
	}
	return why
}

// gap is a time that is not measured.
type gap struct {
	from, to int64
	why      string
}

func gaps(a answers, w window) []gap {
	all := silences("keep", a.keep, w)
	all = append(all, silences("our rule", firing(a.alerts), w)...)
	all = append(all, silences("the Lease", a.lease, w)...)
	all = append(all, unread(a.up, w)...)
	return append(all, oldLease(a.lease, w)...)
}

// firing are the series of our rule while it fires.
func firing(alerts []series) []series {
	var found []series
	for _, s := range alerts {
		if s.labels["alertname"] == ownAlert && s.labels["alertstate"] == record.AlertFiring {
			found = append(found, s)
		}
	}
	return found
}

// silences are where two samples are more than 45 seconds apart. The end of the time counts as a
// sample. So does the start of what was asked for, a minute before the time: without a sample in that
// minute the silence began before it, and reaches to the first sample.
func silences(what string, all []series, w window) []gap {
	var times []int64
	for _, s := range all {
		for _, one := range s.samples {
			times = append(times, one.t)
		}
	}
	if len(times) == 0 {
		return []gap{{w.from, w.to, "no sample of " + what}}
	}
	slices.Sort(times)
	times = append(slices.Insert(times, 0, w.from-lookback.Microseconds()), w.to)
	var found []gap
	for i := 1; i < len(times); i++ {
		if times[i]-times[i-1] > sampleGap.Microseconds() {
			found = append(found, gap{times[i-1], times[i], fmt.Sprintf("samples of %s more than %s apart", what, sampleGap)})
		}
	}
	return found
}

// oldLease finds the samples in which the Lease is old: then kube-state-metrics no longer hears the
// API server, but still gives its old objects.
func oldLease(all []series, w window) []gap {
	var found []gap
	for _, s := range all {
		for _, one := range s.samples {
			renewed, err := strconv.ParseFloat(one.value, 64)
			// Not "older than": a value that is no number is old too.
			fresh := err == nil && float64(one.t)/1e6-renewed <= leaseAge.Seconds()
			if fresh || slices.ContainsFunc(w.stops, func(s stop) bool {
				from, to := s.excused()
				return !s.kubelet && one.t >= from && one.t <= to
			}) {
				continue
			}
			// A gap of one microsecond on each side of the sample: the reading that has it.
			found = append(found, gap{one.t - 1, one.t, fmt.Sprintf("the Lease is more than %.0fs old", leaseAge.Seconds())})
		}
	}
	return found
}

// excused is the time of a stop in which what it takes down is not asked about.
func (s stop) excused() (int64, int64) { return s.start, s.end + afterStop.Microseconds() }

// alertsIn are the alerts with a sample after begin, up to end. Each once, in a fixed order.
func alertsIn(all []series, begin, end int64) record.AlertList {
	var found record.AlertList
	for _, s := range all {
		if slices.ContainsFunc(s.samples, func(one sample) bool { return one.t > begin && one.t <= end }) {
			found = append(found, record.Alert{Name: s.labels["alertname"], State: s.labels["alertstate"],
				Object: object(s.labels)})
		}
	}
	slices.SortFunc(found, func(a, b record.Alert) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.State, b.State), cmp.Compare(a.Object, b.Object))
	})
	return slices.Compact(found)
}

// object says what an alert is about: all labels of its series but its name and state, sorted, each
// value quoted, as {namespace="default",pod="web-0"}. Nothing is left out or joined without quotes,
// so two sets of labels cannot give the same text. Without labels it is {}, never empty.
func object(labels map[string]string) string {
	var parts []string
	for name, value := range labels {
		if name != "__name__" && name != "alertname" && name != "alertstate" {
			parts = append(parts, name+"="+strconv.Quote(value))
		}
	}
	slices.Sort(parts)
	return "{" + strings.Join(parts, ",") + "}"
}
