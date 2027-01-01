package situation

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A made up run: the three files, built write by write. Each write of the cluster is a request in
// the audit log and a call in the log of minus, and one of ours a line in cluster.jsonl too.

type world struct {
	Files
	stream int
}

const (
	us          = "kubernetes-admin"
	kubelet     = "system:node:em1-control-plane"
	controller  = "system:serviceaccount:kube-system:replicaset-controller"
	deployments = "system:serviceaccount:kube-system:deployment-controller"
	putOp       = record.CallPut
	delOp       = record.CallDelete
)

var (
	endMap = object{record.ResourceConfigMaps, "end"}
	keep   = object{record.ResourcePods, "keep"}
	web0   = object{record.ResourcePods, "web-0"}
	cm     = object{record.ResourceConfigMaps, "cm"}
	dep    = object{record.ResourceDeployments, "web"}
	sts    = object{record.ResourceStatefulSets, "web"}
)

// at is a time in seconds as microseconds.
func at(seconds float64) int64 { return int64(seconds*1e6) + 1_000_000 }

func keyOf(o object) string { return "/registry/" + o.resource + "/default/" + o.name }

// newWorld has what every run has: an audit log that began before keep was made, a minus that goes
// on to the end, and our last write, the ConfigMap end.
func newWorld() *world {
	run := record.Run{ID: "r1", Part: record.PartB, Commit: "abc", Format: record.Format2}
	w := &world{Files: Files{Log: record.Log{Run: run}, Cluster: record.Cluster{Run: run}}}
	w.Audit = append(w.Audit, record.AuditEvent{Stage: record.StageResponseStarted, Verb: verbWatch,
		User: "system:apiserver", Resource: record.ResourcePods, URI: "/api/v1/pods?watch=true",
		Start: at(0), End: at(0.1), Code: 200})
	w.ours(verbCreate, keep, 10, 2)
	w.ours(verbCreate, endMap, 800, 95)
	w.call(putOp, object{"leases", "node"}, 900, 99, 100)
	return w
}

// call adds the four lines of a call that etcd accepted.
func (w *world) call(op string, o object, revision int64, from, to float64) {
	w.lines(op, o, record.CallAnswer{Revision: revision, Accepted: true}, from, to)
}

// read adds a read of the key that showed this version.
func (w *world) read(o object, newest int64, from, to float64) {
	w.lines(record.CallRange, o, record.CallAnswer{Revision: 500, Newest: newest, Accepted: true}, from, to)
}

// refused adds a write that etcd refused, and what it showed instead.
func (w *world) refused(o object, newest int64, from, to float64) {
	w.lines(putOp, o, record.CallAnswer{Revision: newest, Newest: newest}, from, to)
}

func (w *world) lines(op string, o object, told record.CallAnswer, from, to float64) {
	w.stream++
	asks := record.Call{CallRequest: &record.CallRequest{Op: op, Key: keyOf(o),
		Condition: record.Number{Set: true, N: -1}}}
	answer := record.Call{CallAnswer: &told}
	message := func(dir string, t float64, c record.Call) record.Message {
		return record.Message{Stream: w.stream, Dir: dir, Pos: 1, TIn: at(t), TOut: at(t) + 10,
			CallIn: &c, CallOut: &c}
	}
	request, response := message(record.DirRequest, from, asks), message(record.DirResponse, to, answer)
	response.TIn, response.TOut = at(to)-10, at(to)
	w.Log.Lines = append(w.Log.Lines, record.Open{Stream: w.stream, Method: "/etcdserverpb.KV/Txn", T: at(from)},
		request, response, record.Close{Stream: w.stream, Status: "OK", T: at(to) + 10})
}

// req adds a line of the audit log. A version of 0 is an answer without one.
func (w *world) req(user, verb, sub string, o object, version int64, from, to float64) {
	e := record.AuditEvent{Stage: record.StageResponseComplete, Verb: verb, User: user, Resource: o.resource,
		Namespace: "default", Name: o.name, Subresource: sub, URI: "/x", Start: at(from), End: at(to), Code: 200}
	if version != 0 {
		e.Answer = &record.AuditAnswer{Name: o.name, Version: fmt.Sprint(version), UID: "uid-" + o.name}
	}
	w.Audit = append(w.Audit, e)
}

// put is a write that begins at t: the request and, within it, the call.
func (w *world) put(user, verb, sub string, o object, revision int64, t float64) {
	version := revision
	if o.resource == record.ResourceConfigMaps {
		version = 0
	}
	w.req(user, verb, sub, o, version, t, t+0.1)
	w.call(putOp, o, revision, t+0.02, t+0.08)
}

// ours is a write of our client.
func (w *world) ours(verb string, o object, revision int64, t float64) {
	w.asked(verb, o, revision, t-0.01, t+0.11, fmt.Sprintf("w%d", revision))
	w.put(us, verb, "", o, revision, t)
}

func (w *world) asked(verb string, o object, revision int64, from, to float64, mark string) {
	op := record.OpUpdate
	if verb == verbCreate {
		op = record.OpCreate
	}
	w.Cluster.Lines = append(w.Cluster.Lines, record.Request{Start: at(from), End: at(to), Who: "one", Op: op,
		Resource: o.resource, Name: o.name, Mark: mark, OK: true, Version: fmt.Sprint(revision)})
}

// watched is a watch of the API server that is sent the change.
func (w *world) watched(o object, revision int64, t float64) {
	w.stream++
	events := record.Events{{Type: record.EventPut, Key: keyOf(o), Revision: revision}}
	w.Log.Lines = append(w.Log.Lines, record.Open{Stream: w.stream, Method: "/etcdserverpb.Watch/Watch", T: at(t)},
		record.Message{Stream: w.stream, Dir: record.DirResponse, Pos: 1, TIn: at(t), TOut: at(t) + 10,
			WatchResponse: &record.WatchResponse{Revision: revision, EventsIn: events, EventsOut: events}})
}

// event is the audit line of the request that fits.
func (w *world) event(verb string, o object, from float64) *record.AuditEvent {
	for i, e := range w.Audit {
		if e.Verb == verb && e.Resource == o.resource && e.Name == o.name && e.Start == at(from) {
			return &w.Audit[i]
		}
	}
	panic(fmt.Sprintf("no audit line: %s %s %v", verb, o, from))
}

func (w *world) dropEvent(verb string, o object, from float64) {
	gone := w.event(verb, o, from)
	start := gone.Start
	w.Audit = slices.DeleteFunc(w.Audit, func(e record.AuditEvent) bool {
		return e.Verb == verb && e.Name == o.name && e.Resource == o.resource && e.Start == start
	})
}

// dropCall takes out all lines of the call that etcd answered with this revision for this object.
func (w *world) dropCall(op string, o object, revision int64) {
	stream := 0
	for _, m := range w.Log.Messages() {
		if m.CallIn != nil && m.Dir == record.DirRequest && m.CallIn.Key == keyOf(o) && m.CallIn.Op == op {
			for _, a := range w.Log.Messages() {
				if a.Stream == m.Stream && a.Dir == record.DirResponse && a.CallIn.Revision == revision {
					stream = m.Stream
				}
			}
		}
	}
	if stream == 0 {
		panic(fmt.Sprintf("no call: %s %s %d", op, o, revision))
	}
	w.Log.Lines = slices.DeleteFunc(w.Log.Lines, func(l record.LogLine) bool {
		switch l := l.(type) {
		case record.Open:
			return l.Stream == stream
		case record.Message:
			return l.Stream == stream
		case record.Close:
			return l.Stream == stream
		}
		return false
	})
}

// message changes the request line or the answer line of the call that began at t.
func (w *world) message(dir string, t float64, change func(*record.Message)) {
	stream := 0
	for _, m := range w.Log.Messages() {
		if m.Dir == record.DirRequest && m.TIn == at(t) {
			stream = m.Stream
		}
	}
	for i, l := range w.Log.Lines {
		if m, ok := l.(record.Message); ok && m.Stream == stream && m.Dir == dir {
			change(&m)
			w.Log.Lines[i] = m
			return
		}
	}
	panic(fmt.Sprintf("no call at %v", t))
}

func refusedWith(t *testing.T, err error, want ...string) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Errorf("refused: %v", err)
		}
		return
	}
	if err == nil {
		t.Errorf("accepted, want refused with %q", want)
		return
	}
	for _, words := range want {
		if !strings.Contains(err.Error(), words) {
			t.Errorf("refused with %q, want the words %q", err, words)
		}
	}
}
