package clusterverdict

// A made up run is a list of writes and a few times. Every file of the folder is made from them:
// cluster.jsonl here and in rounds_test.go, the audit log here, the logs of minus in minus_test.go and
// the rest in folder_test.go. There is no real run of rows 1, 5 and 7 yet, so what a real cluster
// writes is a guess here.

import (
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

var base = time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)

// at is the time s seconds after the run began.
func at(s float64) int64 { return base.UnixMicro() + int64(s*1e6+0.5) }

const commit = "0123456789abcdef"

type object struct{ resource, name string }

func (o object) key() string { return "/registry/" + o.resource + "/default/" + o.name }

var (
	keep     = object{record.ResourcePods, "keep"}
	web0     = object{record.ResourcePods, "web-0"}
	sts      = object{record.ResourceStatefulSets, "web"}
	dep      = object{record.ResourceDeployments, "web"}
	goMarker = object{record.ResourceConfigMaps, "go"}
	ghostMap = object{record.ResourceConfigMaps, "ghost"}
	ghostPod = object{record.ResourcePods, "ghost"}
	reader   = object{record.ResourcePods, "reader"}
	count    = object{record.ResourceConfigMaps, "count"}
)

const (
	us         = "kubernetes-admin"
	kubelet    = "system:node:em1-control-plane"
	controller = "system:serviceaccount:kube-system:statefulset-controller"
)

// change is one write, which is one request of the audit log and one call of minus.
type change struct {
	obj      object
	verb     string // as in the audit log
	user     string
	rev      int64
	from, to float64 // the request
	call     float64 // when the call of minus began
	mark     string  // of a request of ours, "" for a write of another program
	made     float64 // when it took effect
	gone     bool    // a delete call
	marked   bool    // the answer has a deletion time
	silent   bool    // a call without a request of its own, of the request before it
}

func ours(verb string, o object, rev int64, t float64, mark string) change {
	c := theirs(us, verb, o, rev, t)
	c.mark = mark
	return c
}

func theirs(user, verb string, o object, rev int64, t float64) change {
	return change{obj: o, verb: verb, user: user, rev: rev, from: t, to: t + 0.1, call: t + 0.02, made: t + 0.05}
}

// removal is the last delete of a Pod: one request, a put and then a delete.
func removal(o object, rev int64, t float64) []change {
	put := theirs(kubelet, "delete", o, rev, t)
	put.to, put.marked, put.silent = t+0.2, true, true
	del := theirs(kubelet, "delete", o, rev+1, t)
	del.to, del.marked, del.gone, del.call, del.made = t+0.2, true, true, t+0.1, t+0.12
	return []change{put, del}
}

// times are when the restarts are and when the run ends. A test changes them for a short run.
type times struct{ apiStart, apiReady, kubeletStart, kubeletReady, end float64 }

func fullTimes(lastStart float64) times {
	return times{lastStart + 1225, lastStart + 1285, lastStart + 1595, lastStart + 1615, lastStart + 1925}
}

// fixture is one made up run, in pieces that a test can change before it is written.
type fixture struct {
	row     rows.ClusterRow
	variant fired.Variant
	id      string
	want    string
	times   times
	changes []change
	outages []record.Outage

	cluster    []record.ClusterLine
	audit      []record.AuditEvent
	logA, logB record.Log
	metrics    record.Metrics
	alerts     record.Alerts
	log1, log2 string
	name       string // what etcd's checker is to say of run A
}

func rowOf(number int) rows.ClusterRow {
	row, err := rows.ClusterByNumber(number)
	if err != nil {
		panic(err)
	}
	return row
}

// changesOf are the writes of a row. lastStart is when the last request of ours was answered, or the
// last outage ended.
func changesOf(number int, variant fired.Variant) (changes []change, outages []record.Outage, lastStart float64) {
	changes = []change{ours("create", keep, 10, 1, "w1")}
	add := func(c ...change) { changes = append(changes, c...) }
	switch number {
	case 1:
		add(ours("create", sts, 11, 3, "w1"), theirs(controller, "create", web0, 12, 4),
			theirs(kubelet, "patch", web0, 13, 5), ours("create", goMarker, 20, 9, "w1"),
			ours("update", sts, 21, 11, "w2"))
		marked := theirs(controller, "delete", web0, 23, 12)
		marked.marked = true
		add(marked, theirs(kubelet, "patch", web0, 24, 12.5))
		add(removal(web0, 25, 14)...)
		add(theirs(controller, "create", web0, 27, 16))
		lastStart = 11.11
	case 4:
		add(ours("create", ghostMap, 30, 8, "w1"), ours("create", reader, 31, 8.5, "w1"),
			theirs(kubelet, "patch", reader, 32, 9.5))
		lastStart = 8.61
	case 5:
		add(ours("create", dep, 20, 3, "w1"), theirs(controller, "create", object{"pods", "web-a"}, 21, 4),
			ours("create", goMarker, 25, 9, "w1"))
		template, replicas := ours("patch", dep, 32, 11, "w2"), ours("patch", dep, 31, 11.5, "w3")
		// The template patch is held for 2 seconds, and the replicas are patched meanwhile.
		template.to, template.call, template.made = 13.15, 11.02, 13.06
		if variant == fired.Clean {
			template, replicas = ours("patch", dep, 31, 11, "w2"), ours("patch", dep, 32, 11.5, "w3")
		}
		add(template, replicas, theirs(controller, "create", object{"pods", "web-b"}, 36, 14),
			theirs(controller, "create", object{"pods", "web-c"}, 37, 15))
		add(removal(object{"pods", "web-a"}, 38, 17)...)
		add(theirs(controller, "update", dep, 40, 18))
		lastStart = max(template.to, replicas.to) + 0.01
	case 7:
		add(ours("create", count, 11, 3, "w1"))
		for i := range 5 {
			add(ours("update", count, int64(12+i), 9+float64(i), fmt.Sprintf("w%d", i+2)))
		}
		add(ours("create", ghostPod, 17, 15, "w1"), theirs(kubelet, "patch", ghostPod, 18, 17))
		lastStart = 15.11
		if variant != fired.Clean {
			back := record.WhatPutBackOld
			if variant == fired.Twin {
				back = record.WhatPutBackNow
			}
			outages = []record.Outage{{What: record.WhatCopy, Start: at(5), Ready: at(7), Failed: 1},
				{What: back, Start: at(40), Ready: at(42), Failed: 1}}
			lastStart = 42
		}
	}
	return changes, outages, lastStart
}

func newFixture(number int, variant fired.Variant, id string) *fixture {
	changes, outages, lastStart := changesOf(number, variant)
	f := &fixture{row: rowOf(number), variant: variant, id: id, changes: changes, outages: outages,
		times: fullTimes(lastStart), name: "pass"}
	if variant == fired.Break {
		f.name = f.row.Name
	}
	f.want = fmt.Sprintf(`{"row":%d,"variant":"%s","run":"%s","cluster":true,"network":"172.18.0.0/16",`+
		`"kubernetes":"v1.37.0","etcd":"3.6.0"}`,
		number, variant, id)
	return f
}

// endOfRun is the ConfigMap that our client makes after its last round.
var endOfRun = object{record.ResourceConfigMaps, "end"}

// build makes the files from the writes and the times.
func (f *fixture) build() {
	f.changes = append(f.changes, ours("create", endOfRun, 99, f.times.end+0.5, "w1"))
	f.makeCluster()
	f.makeAudit()
	f.logA, f.logB = f.minusLog(record.PartA), f.minusLog(record.PartB)
	f.makeSignals()
}

func (f *fixture) run(part string) record.Run {
	return record.Run{ID: f.id, Part: part, Commit: commit, Format: record.Format2}
}

// audited is a line of the audit log.
func audited(stage, verb, user string, o object, from, to float64) record.AuditEvent {
	return record.AuditEvent{Stage: stage, Verb: verb, User: user, Resource: o.resource, Namespace: "default",
		Name: o.name, URI: "/api/x", Start: at(from), End: at(to), Code: 200}
}

// watchOf is the two lines of a watch that a node or a program opened at t.
func watchOf(user, resource, name string, t float64) []record.AuditEvent {
	o := object{resource, name}
	var lines []record.AuditEvent
	for _, stage := range []string{record.StageResponseStarted, record.StageResponseComplete} {
		e := audited(stage, "watch", user, o, t, t+300)
		e.URI = "/api/v1/" + resource + "?sendInitialEvents=true&watch=true"
		lines = append(lines, e)
	}
	return lines
}

func (f *fixture) makeAudit() {
	first := audited(record.StageResponseStarted, "watch", "system:apiserver", object{resource: "pods"}, 0, 0.1)
	f.audit = []record.AuditEvent{first}
	for _, c := range f.changes {
		if c.silent {
			continue
		}
		e := audited(record.StageResponseComplete, c.verb, c.user, c.obj, c.from, c.to)
		// The answer to a write of a ConfigMap is not logged.
		if c.obj.resource != record.ResourceConfigMaps {
			e.Answer = &record.AuditAnswer{Name: c.obj.name, Version: fmt.Sprint(c.rev), UID: "u-" + c.obj.name}
			if c.marked {
				e.Answer.Deleted = at(c.from)
			}
		}
		f.audit = append(f.audit, e)
	}
	if f.row.Number == 4 {
		f.audit = append(f.audit, watchOf(kubelet, "configmaps", "ghost", 8.8)...)
	}
	f.audit = append(f.audit, watchOf(controller, "pods", "", f.times.apiReady+1)...)
	f.audit = append(f.audit, watchOf(kubelet, "pods", "", f.times.kubeletReady+1)...)
	slices.SortStableFunc(f.audit, func(a, b record.AuditEvent) int { return int(a.End - b.End) })
}
