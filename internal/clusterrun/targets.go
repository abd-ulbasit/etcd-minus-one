package clusterrun

// What Prometheus reads. A target that is never read gives no alert and no error, so that each has
// to be seen. If this were wrong, the alerts about a program could be missing without a word.

import (
	"slices"
	"strings"
)

// targets are those of lab/cluster/prometheus.yml: a job, and the port in the name of the instance.
var targets = []struct {
	what, job, port string
	// onNode says that the target goes away with a stop of ours: the kubelet.
	onNode bool
}{
	{what: "kube-state-metrics, port 8080", job: "kube-state-metrics", port: ":8080"},
	{what: "kube-state-metrics, port 8081", job: "kube-state-metrics", port: ":8081"},
	{what: "the kubelet", job: "kubelet", port: ":10250", onNode: true},
}

// unread are the times in which a target was not read: no sample of up with the value 1.
func unread(up []series, w window) []gap {
	var found []gap
	for _, target := range targets {
		var read []series
		for _, s := range up {
			if s.labels["job"] != target.job || !strings.HasSuffix(s.labels["instance"], target.port) {
				continue
			}
			ones := slices.DeleteFunc(slices.Clone(s.samples), func(one sample) bool { return one.value != "1" })
			if len(ones) > 0 {
				read = append(read, series{samples: ones})
			}
		}
		silent := silences("up of "+target.what, read, w)
		if target.onNode {
			silent = askedParts(silent, w.stops, len(read) > 0)
		}
		found = append(found, silent...)
	}
	return found
}

// askedParts cuts the excused time of each stop out of the silences. What is left on either side
// counts as a silence of its own: a short one is none. Of a target that was never read, every part
// counts.
func askedParts(silent []gap, stops []stop, everRead bool) []gap {
	for _, s := range stops {
		from, to := s.excused()
		var left []gap
		for _, g := range silent {
			if g.to <= from || g.from >= to {
				left = append(left, g)
				continue
			}
			for _, part := range []gap{{g.from, from, g.why}, {to, g.to, g.why}} {
				if part.to-part.from > sampleGap.Microseconds() || !everRead && part.to > part.from {
					left = append(left, part)
				}
			}
		}
		silent = left
	}
	return silent
}
