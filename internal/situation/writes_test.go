package situation

import (
	"cmp"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// busy is a run with every kind of write.
func busy() *world {
	w := newWorld()
	w.read(keep, 0, 1.5, 1.6)
	// A Pod whose name Kubernetes made up: only the answer has it.
	w.put(controller, verbCreate, "", object{record.ResourcePods, "dep-x7"}, 11, 3)
	w.event(verbCreate, object{record.ResourcePods, "dep-x7"}, 3).Name = ""
	w.ours(verbCreate, cm, 12, 4)
	w.put(controller, verbCreate, "", web0, 13, 5)
	// Marked for deletion, and removed: a put and then a delete, whose version the answer has.
	w.put(kubelet, verbDelete, "", web0, 14, 6)
	w.req(kubelet, verbDelete, "", web0, 16, 7, 7.2)
	w.call(putOp, web0, 15, 7.02, 7.06)
	w.call(delOp, web0, 16, 7.1, 7.15)
	// Answered with a Status, which has no version.
	w.req(us, verbDelete, "", dep, 0, 8, 8.1)
	w.call(delOp, dep, 17, 8.02, 8.08)
	w.req(us, verbCreate, "binding", object{record.ResourcePods, "dep-x7"}, 0, 9, 9.1)
	w.call(putOp, object{record.ResourcePods, "dep-x7"}, 18, 9.02, 9.08)
	w.watched(web0, 14, 6.05)
	return w
}

func write(o object, version string, from, to float64, gone bool) cluster.Write {
	return cluster.Write{Resource: o.resource, Name: o.name, Version: version,
		Asked: at(from), Confirmed: at(to), Gone: gone}
}

func TestTheListOfWrites(t *testing.T) {
	x7 := object{record.ResourcePods, "dep-x7"}
	want := []cluster.Write{
		write(keep, "10", 2, 2.1, false), write(x7, "11", 3, 3.1, false), write(cm, "12", 4, 4.1, false),
		write(web0, "13", 5, 5.1, false), write(web0, "14", 6, 6.1, false),
		write(web0, "15", 7, 7.2, false), write(web0, "16", 7, 7.2, true),
		write(dep, "17", 8, 8.1, true), write(x7, "18", 9, 9.1, false),
		write(endMap, "800", 95, 95.1, false),
	}
	got, err := Writes(busy().Files)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

// Each case changes one thing in a good run. No words mean it is still accepted.
var listCases = []struct {
	name   string
	change func(w *world)
	want   []string
}{
	{"two empty logs", func(w *world) { w.Audit, w.Log.Lines = nil, nil }, []string{"no confirmed create of pods keep"}},
	{"the files of two runs", func(w *world) { w.Cluster.Run.ID = "r2" }, []string{"of one run"}},
	{"an audit log that begins too late", func(w *world) { w.Audit = w.Audit[3:] },
		[]string{"from before the create of keep", "no confirmed create of pods keep"}},
	{"an audit log that begins with the create of keep", func(w *world) { w.Audit = w.Audit[1:] },
		[]string{"no line from before the create of pods keep at 3000000"}},
	{"a log of minus that stops early", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Step{What: record.StepKubelet, Start: at(101), Ready: at(102)})
	}, []string{"to its end", "stops at 101000010"}},
	{"a write of ours that minus never saw", func(w *world) { w.dropCall(putOp, cm, 12) },
		[]string{"every confirmed request has a write", "create of configmaps cm at 5000000"}},
	{"a write of a controller that minus never saw", func(w *world) { w.dropCall(putOp, web0, 13) },
		[]string{"a create always has a write of its own", "create of pods web-0 at 6000000", "revision 13"}},
	{"a write in the log of minus without a request", func(w *world) { w.dropEvent(verbCreate, web0, 5) },
		[]string{"no request in the audit log fits", "put of pods web-0, revision 13, at 6020000"}},
	{"a write outside the time of its request", func(w *world) { w.event(verbCreate, web0, 5).End = at(5.05) },
		[]string{"a create always has a write of its own", "revision 13"}},
	{"a version that minus has for another key", func(w *world) {
		w.event(verbDelete, web0, 6).Answer.Version = "13"
		w.event(verbCreate, web0, 5).Answer.Version = "11"
	}, []string{"version of an answer is that of a write of its object", "revision 11, which minus has for pods dep-x7"}},
	{"a watch brought a write that no call made", func(w *world) { w.watched(web0, 55, 6.5) },
		[]string{"made by a call through minus", "PUT of pods web-0, revision 55"}},
	{"the watch has the write of a request, and no call does", func(w *world) {
		w.dropCall(putOp, web0, 14)
		w.event(verbDelete, web0, 6).Answer = nil
		w.req(kubelet, verbPatch, "status", web0, 0, 6, 6.1)
		w.dropEvent(verbPatch, web0, 6)
		w.dropEvent(verbDelete, web0, 6)
	}, []string{"made by a call through minus", "revision 14"}},
	{"the last delete of a Pod with the put alone", func(w *world) { w.dropCall(delOp, web0, 16) },
		[]string{"changed nothing and read the key", "delete of pods web-0 at 8000000", "revision 16"}},
	{"an eviction", func(w *world) {
		x7 := object{record.ResourcePods, "dep-x7"}
		w.req(us, verbCreate, "eviction", x7, 0, 20, 20.2)
		w.call(putOp, x7, 40, 20.02, 20.06)
		w.call(putOp, x7, 41, 20.1, 20.15)
	}, []string{"no row makes an eviction", "the create of pods dep-x7 at 21000000"}},
	{"the answer leaves after the request ended, minus had it before", func(w *world) {
		w.message(record.DirResponse, 5.02, func(m *record.Message) { m.TOut = at(5.2) })
	}, nil},
	{"minus got the answer after the request ended", func(w *world) {
		w.message(record.DirResponse, 5.02, func(m *record.Message) { m.TIn, m.TOut = at(5.11), at(5.2) })
	}, []string{"a create always has a write of its own", "revision 13"}},
	{"a create without a write of its own", func(w *world) {
		w.req(us, verbCreate, "", web0, 16, 20, 20.1)
		w.read(web0, 16, 20.02, 20.05)
	}, []string{"a create always has a write of its own", "create of pods web-0 at 21000000", "revision 16"}},
	{"a create that read, beside a request that did not", func(w *world) {
		w.req(us, verbCreate, "", web0, 14, 6.01, 6.2)
		w.read(web0, 14, 6.12, 6.15)
	}, []string{"a create always has a write of its own", "revision 14"}},
	{"two of three requests with one version never read", func(w *world) {
		w.req(us, verbDelete, "", web0, 14, 6.01, 6.2)
		w.req(us, verbDelete, "", web0, 14, 6.015, 6.4)
		w.read(web0, 14, 6.3, 6.35)
	}, []string{"one write is of one request", "pods web-0, revision 14"}},
	{"our write was asked after our request ended", func(w *world) {
		q := w.Cluster.Lines[2].(record.Request)
		q.Start, q.End = at(3), at(3.9)
		w.Cluster.Lines[2] = q
	}, []string{"every accepted write of ours is in both logs", "configmaps cm"}},
	{"the audit log has our request from before we sent it", func(w *world) { ourTime(w, 4.001, 4.11) },
		[]string{"inside our time from sending to answer", "create of configmaps cm"}},
	{"the audit log has our request ending after we had the answer", func(w *world) { ourTime(w, 3.99, 4.099) },
		[]string{"inside our time from sending to answer", "create of configmaps cm"}},
	{"our request is exactly our time", func(w *world) { ourTime(w, 4, 4.1) }, nil},
	{"a create answered with the version of a delete", func(w *world) {
		x := object{record.ResourcePods, "x"}
		w.req(us, verbCreate, "", x, 31, 20, 20.3)
		w.call(delOp, x, 31, 20.1, 20.15)
	}, []string{"a create always has a write of its own", "create of pods x at 21000000", "revision 31"}},
	{"a request that read a version no call made", func(w *world) {
		w.req(us, verbPatch, "status", web0, 77, 20, 20.1)
		w.read(web0, 77, 20.02, 20.05)
	}, []string{"changed nothing and read the key", "revision 77"}},
	{"a watch shows the delete of what was put", func(w *world) {
		w.watched(web0, 13, 6.5)
		w.lastEvent(record.EventDelete)
	}, []string{"made by a call through minus", "DELETE of pods web-0, revision 13"}},
	{"a watch shows a put of what was deleted", func(w *world) { w.watched(web0, 16, 7.5) },
		[]string{"made by a call through minus", "PUT of pods web-0, revision 16"}},
	{"one revision for two writes", func(w *world) {
		w.put(us, verbCreate, "", object{record.ResourcePods, "y"}, 18, 30)
	}, []string{"etcd gives each revision once", "pods y, revision 18", "pods dep-x7"}},
	{"a later write of a key at a lower revision", func(w *world) {
		w.put(us, verbUpdate, "", web0, 9, 30)
	}, []string{"the writes of a key grow", "pods web-0, revision 9", "was answered"}},
	{"a lower revision of a key while the other write was under way", func(w *world) {
		w.put(us, verbUpdate, "", web0, 9, 5.01)
	}, nil},
	{"an older copy was put back, and the numbers come again", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: record.WhatPutBackOld, Start: at(25), Ready: at(27)})
		w.put(us, verbUpdate, "", web0, 13, 30)
	}, nil},
	{"the latest state was put back, and a number comes again", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: record.WhatPutBackNow, Start: at(25), Ready: at(27)})
		w.put(us, verbUpdate, "", web0, 13, 30)
	}, []string{"etcd gives each revision once"}},
	{"our write of end is missing", func(w *world) {
		w.dropEvent(verbCreate, endMap, 95)
		w.dropCall(putOp, endMap, 800)
		w.Cluster.Lines = slices.DeleteFunc(w.Cluster.Lines, func(l record.ClusterLine) bool {
			q, ok := l.(record.Request)
			return ok && q.Name == "end"
		})
	}, []string{"our last write is the create of the ConfigMap end"}},
	{"we wrote after end", func(w *world) { w.ours(verbCreate, object{record.ResourceConfigMaps, "late"}, 810, 97) },
		[]string{"our last write is the create of the ConfigMap end", "configmaps late"}},
	{"end was made before the last round ended", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Round{Start: at(94), End: at(95)})
	}, []string{"after the last round", "sent at 95990000", "ended at 96000000"}},
	{"end was made after the last round", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Round{Start: at(90), End: at(94)})
	}, nil},
	{"a version that only a read of that revision answers", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.lines(record.CallRange, web0, record.CallAnswer{Revision: 16, Newest: 15, Accepted: true}, 20.02, 20.05)
	}, []string{"changed nothing and read the key", "revision 16"}},
	{"the read that showed the version was of another key", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.read(cm, 16, 20.02, 20.05)
	}, []string{"changed nothing and read the key", "revision 16"}},
	{"a request that removes nothing holds the delete its version names", func(w *world) {
		w.req(us, verbUpdate, "", dep, 41, 20, 20.3)
		w.call(putOp, dep, 40, 20.02, 20.05)
		w.call(delOp, dep, 41, 20.1, 20.15)
	}, []string{"no request in the audit log fits the put of deployments web, revision 40"}},
	{"a Pod delete whose version names a put holds another put", func(w *world) {
		w.call(putOp, web0, 9, 6.01, 6.015)
	}, []string{"no request in the audit log fits the put of pods web-0, revision 9"}},
	{"the put of a removal ends as its delete begins", func(w *world) {
		w.message(record.DirResponse, 7.02, func(m *record.Message) { m.TIn = at(7.1) })
	}, nil},
	{"a put and a delete in one request for a ConfigMap", func(w *world) {
		w.req(us, verbPatch, "", cm, 0, 20, 20.3)
		w.call(putOp, cm, 40, 20.02, 20.05)
		w.call(delOp, cm, 41, 20.1, 20.15)
	}, []string{"one request is one write", "patch of configmaps cm", "revisions 40 and 41"}},
	{"a put and a delete in one delete of a Deployment", func(w *world) {
		w.req(us, verbDelete, "", dep, 0, 20, 20.3)
		w.call(putOp, dep, 40, 20.02, 20.05)
		w.call(delOp, dep, 41, 20.1, 20.15)
	}, []string{"one request is one write", "delete of deployments web"}},
	// No version in the answer, so the delete takes whatever lies within it.
	{"two puts in one Pod delete", func(w *world) {
		w.req(us, verbDelete, "", web0, 0, 20, 20.3)
		w.call(putOp, web0, 40, 20.02, 20.05)
		w.call(putOp, web0, 41, 20.1, 20.15)
	}, []string{"one request is one write", "revisions 40 and 41"}},
	{"two deletes in one Pod delete", func(w *world) {
		w.req(us, verbDelete, "", web0, 0, 20, 20.3)
		w.call(delOp, web0, 40, 20.02, 20.05)
		w.call(delOp, web0, 41, 20.1, 20.15)
	}, []string{"one request is one write", "revisions 40 and 41"}},
	{"a put, a delete and a put in one Pod delete", func(w *world) {
		w.req(us, verbDelete, "", web0, 0, 20, 20.3)
		w.call(putOp, web0, 40, 20.02, 20.05)
		w.call(delOp, web0, 41, 20.1, 20.15)
		w.call(putOp, web0, 42, 20.2, 20.25)
	}, []string{"one request is one write", "delete of pods web-0"}},
	{"one request is one write, also after a failed request", func(w *world) {
		w.req(us, verbPatch, "", web0, 0, 1.2, 1.3)
		w.Audit[len(w.Audit)-1].Code = 409
		w.call(putOp, cm, 40, 4.03, 4.07)
	}, []string{"one request is one write", "create of configmaps cm"}},
	{"a request answered with code 300", func(w *world) { w.event(verbCreate, web0, 5).Code = 300 },
		[]string{"fits only a request which ended with an error", "code 300"}},
	{"a call that begins with its request and ends with it", func(w *world) {
		w.req(us, verbPatch, "", web0, 40, 20, 20.1)
		w.call(putOp, web0, 40, 20, 20.1)
		w.message(record.DirResponse, 20, func(m *record.Message) { m.TIn = at(20.1) })
	}, nil},
	{"the failed request began with the call", func(w *world) { failedAround(w, web0.name, 20, 20.1) },
		[]string{"fits only a request which ended with an error"}},
	{"the failed request ended as the call began", func(w *world) { failedAround(w, web0.name, 19, 20) },
		[]string{"fits only a request which ended with an error"}},
	{"the failed request had no name yet", func(w *world) { failedAround(w, "", 19, 21) },
		[]string{"fits only a request which ended with an error"}},
	{"the failed request was for another Pod", func(w *world) { failedAround(w, "other", 19, 21) },
		[]string{"no request in the audit log fits the put of pods web-0, revision 40"}},
	{"a get and an ended watch are no writes", func(w *world) {
		w.req(us, "get", "", cm, 0, 20, 21)
		w.req(us, verbWatch, "", cm, 0, 20, 21)
	}, nil},
	{"an audit line logged as keep was created", func(w *world) { w.Audit[0].End = at(2) },
		[]string{"no line from before the create of pods keep"}},
	{"minus stops as the run ends", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Step{What: record.StepKubelet, Start: at(99), Ready: at(100) + 10})
	}, nil},
	{"a write of a key asked as the other was answered", func(w *world) {
		y := object{record.ResourcePods, "y"}
		w.put(us, verbCreate, "", y, 50, 30)
		w.put(us, verbUpdate, "", y, 45, 30.07)
		w.message(record.DirRequest, 30.09, func(m *record.Message) { m.TIn = at(30.08) - 10 })
	}, nil},
	{"our write is in both logs with its version, wherever its line is", func(w *world) {
		q := w.Cluster.Lines[2].(record.Request)
		q.Version = "99"
		w.Cluster.Lines[2] = q
		w.Cluster.Lines = slices.Insert(w.Cluster.Lines, 0, record.ClusterLine(record.Round{Start: at(0.5), End: at(0.6)}))
	}, []string{"every accepted write of ours is in both logs", `"99"`}},
	{"end was sent as the last round ended", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Round{Start: at(90), End: endSent(w)})
	}, []string{"after the last round"}}, // not over yet, as package cluster has it
	{"end failed after the last round, and a second one worked", func(w *world) {
		w.Cluster.Lines = slices.Insert(w.Cluster.Lines, 0, record.ClusterLine(record.Request{Start: endSent(w) - 2000,
			End: endSent(w) - 1000, Who: "one", Op: record.OpCreate, Resource: record.ResourceConfigMaps, Name: "end",
			Mark: "w1", Error: "timeout"}))
	}, []string{"once", "sent at 95988000 failed"}},
	{"another write of ours was sent with end", func(w *world) {
		w.ours(verbCreate, object{record.ResourceConfigMaps, "late"}, 810, 95)
	}, []string{"our last write is the create of the ConfigMap end", "configmaps late", "sent at 95990000"}},
	{"our end failed", func(w *world) { lastIs(w, func(q *record.Request) { q.OK = false }) },
		[]string{"has 0 accepted creates of it"}},
	{"our write of end was an update", func(w *world) { lastIs(w, func(q *record.Request) { q.Op = record.OpUpdate }) },
		[]string{"has 0 accepted creates of it"}},
	{"end is a Pod", func(w *world) { lastIs(w, func(q *record.Request) { q.Resource = record.ResourcePods }) },
		[]string{"has 0 accepted creates of it"}},
	{"a second accepted create of end", func(w *world) { w.ours(verbCreate, endMap, 810, 97) },
		[]string{"has 2 accepted creates of it"}},
	{"an empty log of minus beside a good audit log", func(w *world) { w.Log.Lines = nil },
		[]string{"the log of minus stops at 0"}},
	{"an empty audit log beside a good log of minus", func(w *world) { w.Audit = nil },
		[]string{"no confirmed create of pods keep"}},
	{"a round ended after end was sent, and its line is not the last of the rounds", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Round{Start: at(94), End: at(97)},
			record.Round{Start: at(80), End: at(81)})
	}, []string{"made after the last round"}},
	{"a call asked just before an older copy is put back is of the life before", func(w *world) {
		askedAroundThePutBack(w, 60, 55)
	}, nil},
	{"a call of the life before has a lower revision than one of its key before", func(w *world) {
		askedAroundThePutBack(w, 50, 45)
		w.put(us, verbUpdate, "", object{record.ResourcePods, "y"}, 60, 10)
	}, []string{"the writes of a key grow", "revision 50", "revision 60"}},
	{"a call asked after an older copy was put back may have a lower revision", func(w *world) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: record.WhatPutBackOld, Start: at(25), Ready: at(27)})
		w.put(us, verbUpdate, "", web0, 8, 30)
	}, nil},
	{"minus did not send on a change that no call made", func(w *world) {
		w.watched(web0, 55, 6.5)
		m := w.Log.Lines[len(w.Log.Lines)-1].(record.Message)
		watch := *m.WatchResponse
		watch.EventsOut = record.Events{}
		m.WatchResponse = &watch
		w.Log.Lines[len(w.Log.Lines)-1] = m
	}, []string{"made by a call through minus", "revision 55"}},
	{"two writes of one ConfigMap in one request", func(w *world) { w.call(putOp, cm, 30, 4.03, 4.07) },
		[]string{"one request is one write", "create of configmaps cm", "revisions 12 and 30"}},
	{"a write that fits two requests", func(w *world) { w.req(us, verbPatch, "", cm, 0, 4.01, 4.09) },
		[]string{"a write that no version names fits one request", "revision 12"}},
	{"an update without a write and without a read", func(w *world) { w.req(us, verbUpdate, "", web0, 16, 20, 20.1) },
		[]string{"changed nothing and read the key", "update of pods web-0 at 21000000", "revision 16"}},
	{"the same with a read of its key", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.read(web0, 16, 20.02, 20.05)
	}, nil},
	{"the same with a write that etcd refused", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.refused(web0, 16, 20.02, 20.05)
	}, nil},
	{"a read that showed another version", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.read(web0, 15, 20.02, 20.05)
	}, []string{"changed nothing and read the key"}},
	{"a read after the request ended", func(w *world) {
		w.req(us, verbUpdate, "", web0, 16, 20, 20.1)
		w.read(web0, 16, 20.2, 20.3)
	}, []string{"changed nothing and read the key"}},
	{"a delete asked twice, the second reads", func(w *world) {
		w.req(us, verbDelete, "", web0, 14, 6.01, 6.2)
		w.read(web0, 14, 6.12, 6.15)
	}, nil},
	{"two requests with one version, neither reads", func(w *world) { w.req(us, verbDelete, "", web0, 14, 6.01, 6.2) },
		[]string{"one write is of one request", "pods web-0, revision 14"}},
	{"a version-less request without a write", func(w *world) { w.req(us, verbPatch, "", cm, 0, 20, 20.1) },
		[]string{"has none, and its answer has no version"}},
	{"a create that takes a delete", func(w *world) {
		w.req(us, verbCreate, "", cm, 0, 20, 20.1)
		w.call(delOp, cm, 40, 20.02, 20.08)
	}, []string{"no request in the audit log fits the delete of configmaps cm, revision 40"}},
	{"the answer line before the request line", func(w *world) {
		i := slices.IndexFunc(w.Log.Lines, func(l record.LogLine) bool { _, ok := l.(record.Message); return ok })
		w.Log.Lines[i], w.Log.Lines[i+1] = w.Log.Lines[i+1], w.Log.Lines[i]
	}, nil},
	{"a call whose only request timed out", func(w *world) {
		e := w.event(verbCreate, web0, 5)
		e.Code, e.Message, e.Answer = 504, "Timeout", nil
		e.End = at(5.05) // etcd answered later
	}, []string{"fits only a request which ended with an error", "code 504 Timeout", "revision 13"}},
	{"a request that closed early", func(w *world) { w.event(verbCreate, web0, 5).Message = closedEarly },
		[]string{"ended with an error", "Connection closed early"}},
	{"a handler that panicked", func(w *world) { w.event(verbCreate, web0, 5).Stage = record.StagePanic },
		[]string{"ended with an error"}},
	{"a deletecollection", func(w *world) { w.req(us, "deletecollection", "", object{record.ResourcePods, ""}, 0, 20, 21) },
		[]string{"deletecollection of pods at 21000000 names none"}},
	{"a delete of a range of keys", func(w *world) {
		w.call(delOp, object{record.ResourcePods, ""}, 40, 20, 21)
		w.message(record.DirRequest, 20, func(m *record.Message) { m.CallOut.End = "/registry/pods0" })
	}, []string{"every write names one object"}},
	{"a confirmed request without a name", func(w *world) { w.req(us, verbCreate, "", object{record.ResourcePods, ""}, 0, 20, 21) },
		[]string{"has no name"}},
	{"a call with an answer and no request line", func(w *world) {
		i := slices.IndexFunc(w.Log.Lines, func(l record.LogLine) bool { _, ok := l.(record.Message); return ok })
		w.Log.Lines = slices.Delete(w.Log.Lines, i, i+1)
	}, []string{"every call of minus has one request line"}},
	{"our version is another", func(w *world) {
		q := w.Cluster.Lines[2].(record.Request)
		q.Version = "99"
		w.Cluster.Lines[2] = q
	}, []string{"every accepted write of ours is in both logs", "configmaps cm", `"99"`}},
	{"a write without its answer line", func(w *world) {
		w.call(putOp, web0, 60, 30, 31)
		i := len(w.Log.Lines) - 2
		w.Log.Lines = slices.Delete(w.Log.Lines, i, i+1)
	}, []string{"has its answer line", "put of pods web-0"}},
	{"a read without its answer line", func(w *world) {
		w.read(web0, 16, 30, 31)
		i := len(w.Log.Lines) - 2
		w.Log.Lines = slices.Delete(w.Log.Lines, i, i+1)
	}, nil},
	{"three writes for the last delete of a Pod", func(w *world) { w.call(putOp, web0, 25, 7.07, 7.09) },
		[]string{"one request is one write, or the put and the delete", "revisions 15 and 25"}},
	{"a request that minus did not send on", func(w *world) {
		w.call(putOp, web0, 50, 30, 31)
		w.message(record.DirRequest, 30, func(m *record.Message) { m.CallOut, m.TOut, m.HashOut = nil, 0, "" })
	}, nil},
	{"lines that are not of our objects", func(w *world) {
		w.req(us, verbUpdate, "", object{"events", "e"}, 1, 20, 21)
		w.req(us, verbUpdate, "", web0, 1, 20, 21)
		w.Audit[len(w.Audit)-1].Namespace = "kube-system"
		w.req(us, verbUpdate, "", web0, 1, 20, 21)
		w.Audit[len(w.Audit)-1].Stage = record.StageResponseStarted
		w.Cluster.Lines = append(w.Cluster.Lines, record.Request{Start: at(20), End: at(21), Op: record.OpUpdate,
			Resource: record.ResourcePods, Name: "web-0", Error: "409"})
		w.watched(object{"events", "e"}, 70, 22)
	}, nil},
	{"two watches with lost writes", func(w *world) {
		w.watched(web0, 56, 6.5)
		w.watched(web0, 55, 6.6)
	}, []string{"revision 55"}},
	{"the audit log of another run", func(w *world) {
		for i := range w.Audit {
			w.Audit[i].Start += at(1000)
			w.Audit[i].End += at(1000)
		}
		w.Audit[0].Start, w.Audit[0].End = at(0), at(0.1)
	}, []string{"a create always has a write of its own", "create of pods keep", "revision 10"}},
}

func TestTheListRefuses(t *testing.T) {
	for _, c := range listCases {
		t.Run(c.name, func(t *testing.T) {
			w := busy()
			c.change(w)
			list, err := Writes(w.Files)
			refusedWith(t, err, c.want...)
			if err != nil && list != nil {
				t.Errorf("a refused run has a list: %v", list)
			}
		})
	}
}

// A write that two requests name is confirmed when the first of them was answered.
func TestASharedWriteIsConfirmedByTheFirstAnswer(t *testing.T) {
	w := busy()
	w.req(us, verbDelete, "", web0, 14, 6.01, 6.2)
	w.read(web0, 14, 6.12, 6.15)
	list, err := Writes(w.Files)
	if want := write(web0, "14", 6, 6.1, false); err != nil || !slices.Contains(list, want) {
		t.Errorf("got %+v, %v\nwant it to have %+v", list, err, want)
	}
}

// lastEvent changes the type of the event of the watch that was added last.
func (w *world) lastEvent(typ string) {
	m := w.Log.Lines[len(w.Log.Lines)-1].(record.Message)
	watch := *m.WatchResponse
	watch.EventsIn = record.Events{watch.EventsIn[0]}
	watch.EventsIn[0].Type = typ
	m.WatchResponse = &watch
	w.Log.Lines[len(w.Log.Lines)-1] = m
}

// askedAroundThePutBack writes y with the revision first, in a call that is asked at 20.02, before
// an older copy is put back from 20.05, and answered at 20.08. y is written again at 30.
func askedAroundThePutBack(w *world, first, later int64) {
	y := object{record.ResourcePods, "y"}
	w.put(us, verbCreate, "", y, first, 20)
	w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: record.WhatPutBackOld, Start: at(20.05), Ready: at(22)})
	w.put(us, verbUpdate, "", y, later, 30)
}

// failedAround is a write of web-0 that fits no confirmed request, beside a failed create of this
// name.
func failedAround(w *world, name string, from, to float64) {
	w.call(putOp, web0, 40, 20, 20.05)
	w.req(us, verbCreate, "", object{record.ResourcePods, name}, 0, from, to)
	w.Audit[len(w.Audit)-1].Code = 504
}

// lastIs changes our line of the ConfigMap end.
func lastIs(w *world, change func(*record.Request)) {
	for i, line := range w.Cluster.Lines {
		if q, ok := line.(record.Request); ok && q.Name == "end" {
			change(&q)
			w.Cluster.Lines[i] = q
		}
	}
}

// endSent is when our client says it sent the create of end.
func endSent(w *world) int64 {
	var sent int64
	lastIs(w, func(q *record.Request) { sent = q.Start })
	return sent
}

// Only a key of a Pod, ConfigMap, StatefulSet or Deployment in default is one of our objects.
func TestTheKeysOfOurObjects(t *testing.T) {
	if o, ok := objectOf("/registry/pods/default/web-0"); !ok || o != web0 {
		t.Errorf("got %v %v, want %v", o, ok, web0)
	}
	for _, key := range []string{
		"x/registry/pods/default/web-0", "/other/pods/default/web-0", "/registry/secrets/default/web-0",
		"/registry/pods/kube-system/web-0", "/registry/pods/default/", "/registry/pods/default",
		"/registry/pods/default/web-0/more",
	} {
		if o, ok := objectOf(key); ok {
			t.Errorf("%q is taken as %v", key, o)
		}
	}
}

// shuffle puts the lines of all three files in a made up order.
func shuffle(r *rand.Rand, f *Files) {
	r.Shuffle(len(f.Audit), func(i, j int) { f.Audit[i], f.Audit[j] = f.Audit[j], f.Audit[i] })
	r.Shuffle(len(f.Log.Lines), func(i, j int) { f.Log.Lines[i], f.Log.Lines[j] = f.Log.Lines[j], f.Log.Lines[i] })
	lines := f.Cluster.Lines
	r.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
}

func sorted(list []cluster.Write) []cluster.Write {
	return slices.SortedFunc(slices.Values(list), func(a, b cluster.Write) int { return cmp.Compare(a.Version, b.Version) })
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// The order of the lines changes neither the list nor the words of a refusal.
func TestTheOrderOfTheLinesDoesNotCount(t *testing.T) {
	const runs, seed = 200, 20270101
	t.Logf("seed %d, %d orders of each case", seed, runs)
	r := rand.New(rand.NewPCG(seed, 0))
	for _, c := range listCases {
		// These two cases are about a place in the file.
		if c.name == "an audit log that begins too late" || c.name == "an audit log that begins with the create of keep" {
			continue
		}
		w := busy()
		c.change(w)
		list, err := Writes(w.Files)
		for i := range runs {
			shuffle(r, &w.Files)
			again, refused := Writes(w.Files)
			if text(refused) != text(err) || !reflect.DeepEqual(sorted(again), sorted(list)) {
				t.Fatalf("%s, order %d: got %v %v, before %v %v", c.name, i, again, refused, list, err)
			}
		}
	}
}

func TestTheEndOfARunIsItsLastLine(t *testing.T) {
	lines := []record.ClusterLine{record.Request{End: 4}, record.Round{End: 7}, record.Step{Ready: 5},
		record.Outage{Ready: 6}, record.Pair{}}
	for i, want := range []int64{4, 7, 7, 7, 7} {
		if got := endOfRun(record.Cluster{Lines: lines[:i+1]}); got != want {
			t.Errorf("%d lines: %d, want %d", i+1, got, want)
		}
	}
}

// shiftMinus moves every time of the log of minus, as a clock that was set during a run would.
func shiftMinus(f *Files, by int64) {
	for i, line := range f.Log.Lines {
		switch l := line.(type) {
		case record.Open:
			l.T += by
			f.Log.Lines[i] = l
		case record.Message:
			l.TIn += by
			if l.TOut != 0 {
				l.TOut += by
			}
			f.Log.Lines[i] = l
		case record.Close:
			l.T += by
			f.Log.Lines[i] = l
		}
	}
}

// The skew that a cluster on this machine really had: 120 ms, both ways.
func TestAClockOfMinusThatIsOffIsRefused(t *testing.T) {
	for by, want := range map[int64]string{
		120_000:  "a create always has a write of its own",
		-120_000: "a create always has a write of its own",
	} {
		w := busy()
		shiftMinus(&w.Files, by)
		_, err := Writes(w.Files)
		refusedWith(t, err, want)
	}
}

// ourTime changes when our client says it sent the create of cm and had the answer. The audit log
// has the request from 4 to 4.1.
func ourTime(w *world, from, to float64) {
	q := w.Cluster.Lines[2].(record.Request)
	q.Start, q.End = at(from), at(to)
	w.Cluster.Lines[2] = q
}
