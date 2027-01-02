package situation

import (
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// The good logs of each row and variant, made from the lines of the formats and of issue 124.

func rowOf(number int) rows.ClusterRow {
	row, err := rows.ClusterByNumber(number)
	if err != nil {
		panic(err)
	}
	return row
}

// podDelete is a delete of web-0 that marks it, answered with the deletion time.
func (w *world) podDelete(user string, revision int64, t float64) {
	w.put(user, verbDelete, "", web0, revision, t)
	w.event(verbDelete, web0, t).Answer.Deleted = at(t)
}

// row1: GO at goAt, the delete marks web-0 at revision 23.
func row1(goAt float64) (*world, fired.Report) {
	w := newWorld()
	w.ours(verbCreate, sts, 11, 3)
	w.put(controller, verbCreate, "", web0, 12, 4)
	w.ours(verbCreate, marker, 20, goAt)
	w.ours(verbUpdate, sts, 21, 11)
	w.put(kubelet, verbPatch, "status", web0, 22, 11.5)
	w.podDelete(controller, 23, 12)
	w.put(kubelet, verbPatch, "status", web0, 24, 12.5)
	// The kubelet removes it: a put and a delete.
	w.req(kubelet, verbDelete, "", web0, 26, 14, 14.2)
	w.event(verbDelete, web0, 14).Answer.Deleted = at(14)
	w.call(putOp, web0, 25, 14.02, 14.06)
	w.call(delOp, web0, 26, 14.1, 14.15)
	return w, fired.Report{Revision: 23}
}

var (
	ghostMap = object{record.ResourceConfigMaps, "ghost"}
	reader   = object{record.ResourcePods, "reader"}
)

// asks adds the two lines of a watch of ghost that began at t.
func (w *world) asks(user string, t float64) {
	for stage, end := range map[string]float64{record.StageResponseStarted: t + 0.01, record.StageResponseComplete: 300} {
		w.Audit = append(w.Audit, record.AuditEvent{Stage: stage, Verb: verbWatch, User: user,
			Resource: record.ResourceConfigMaps, Namespace: "default", Name: "ghost", Code: 200, Start: at(t), End: at(end),
			URI: "/api/v1/namespaces/default/configmaps?fieldSelector=metadata.name%3Dghost&sendInitialEvents=true&watch=true"})
	}
}

// row4: ghost is created at 10, the node asks at askedAt, minus lets go at 12. The status of reader
// is written at statusAt.
func row4(user string, askedAt, statusAt float64) (*world, fired.Report) {
	w := newWorld()
	w.ours(verbCreate, ghostMap, 30, 10)
	w.ours(verbCreate, reader, 31, 10.2)
	w.asks(user, askedAt)
	w.put(kubelet, verbPatch, "status", reader, 32, statusAt)
	return w, fired.Report{Got: []fired.Got{{Stream: 7, T: at(12.5)}, {Stream: 5, T: at(12)}}}
}

// rollout says when row 5's requests and calls are made.
type rollout struct {
	variant fired.Variant
	// The template patch is held from held to release. The replicas are patched at replicasAt.
	held, release, replicasAt float64
	goAt                      float64
}

var usualRollout = map[fired.Variant]rollout{
	fired.Break: {fired.Break, 11.05, 13.05, 11.5, 10},
	fired.Twin:  {fired.Twin, 11.05, 13.05, 11.5, 10},
	fired.Clean: {fired.Clean, 0, 0, 11.5, 10},
}

// patch is a patch of our client and its request in the audit log.
func (w *world) patch(mark string, version int64, from, to float64) {
	w.asked(verbPatch, dep, version, from-0.01, to+0.01, mark)
	w.req(us, verbPatch, "", dep, version, from, to)
}

func row5(p rollout) (*world, fired.Report) {
	w := newWorld()
	w.ours(verbCreate, dep, 20, 3)
	w.ours(verbCreate, marker, 25, p.goAt)
	first, second := int64(32), int64(31)
	if p.variant == fired.Clean {
		first, second = 31, 32
		w.patch("w2", first, 11, 11.1)
		w.call(putOp, dep, first, 11.02, 11.08)
	} else {
		w.patch("w2", first, 11, p.release+0.1)
		w.held(p, first, second)
	}
	w.patch("w3", second, p.replicasAt, p.replicasAt+0.1)
	w.call(putOp, dep, second, p.replicasAt+0.02, p.replicasAt+0.08)
	w.put(deployments, verbUpdate, "status", dep, 40, 15)
	return w, fired.Report{}
}

// held is the call that minus holds. The twin's is refused, and the patch is written after it.
func (w *world) held(p rollout, first, second int64) {
	did, told := record.DidAltered, record.CallAnswer{Revision: first, Accepted: true}
	if p.variant == fired.Twin {
		did, told = record.DidHeld, record.CallAnswer{Revision: second, Newest: second}
		w.call(putOp, dep, first, p.release+0.06, p.release+0.08)
	}
	w.lines(putOp, dep, told, p.held, p.release+0.04)
	w.message(record.DirRequest, p.held, func(m *record.Message) { m.Did, m.TOut = did, at(p.release) })
}

var (
	ghostPod = object{record.ResourcePods, "ghost"}
	countMap = object{record.ResourceConfigMaps, "count"}
)

// round is one round at t: ghost runs and is Ready, and the API server is at this attempt.
func (w *world) round(t float64, attempt int64) {
	found := true
	w.Cluster.Lines = append(w.Cluster.Lines, record.Round{Start: at(t), End: at(t + 0.5),
		Gets: record.Gets{{Resource: record.ResourcePods, Name: "ghost", Asked: record.Asked{OK: true}, Found: &found,
			Pod: &record.Pod{Name: "ghost", UID: "u-ghost", Ready: true}}},
		Node: record.NodeReading{Asked: record.Asked{OK: true}, Items: record.NodePods{{Name: "ghost", UID: "u-ghost",
			Containers: record.Containers{{Name: "c", State: record.StateRunning}}}}},
		Programs: record.ProgramReading{Asked: record.Asked{Start: at(t), End: at(t + 0.4), OK: true},
			Programs: &record.Programs{APIServer: record.StaticPod{Attempt: attempt, Start: at(0)}}}})
}

// row7: count is created at 6 and updated 5 times from 12.5 on. ghost is created at 15.
func row7(variant fired.Variant) (*world, fired.Report) {
	return row7Count(variant, 6, 12.5, 13, 13.5, 14, 14.5)
}

// row7Count: etcd stops from 10 to 12 and from 30 to 32, and our restart of the API server is at 50.
// count is created and updated at these times, which go up.
func row7Count(variant fired.Variant, createdAt float64, updatedAt ...float64) (*world, fired.Report) {
	w := newWorld()
	row := rowOf(7)
	whats := map[fired.Variant][]string{fired.Break: row.BreakOutages, fired.Twin: row.TwinOutages}[variant]
	for i, what := range whats {
		start := float64(10 + 20*i)
		w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: what, Start: at(start), Ready: at(start + 2)})
	}
	w.round(5, 0)
	w.ours(verbCreate, countMap, 20, createdAt)
	for i, t := range updatedAt {
		revision := int64(21 + i)
		if t > 15 {
			revision += 10 // after ghost, whose revision is 30
		}
		if t < createdAt {
			revision -= 6 // before count, whose revision is 20
		}
		w.ours(verbPatch, countMap, revision, t)
	}
	w.ours(verbCreate, ghostPod, 30, 15)
	w.round(20, 0)
	w.round(40, 0)
	w.Cluster.Lines = append(w.Cluster.Lines, record.Step{What: record.StepAPIServer, Start: at(50), Ready: at(55)})
	// Our restart starts a new attempt.
	w.round(60, 1)
	return w, fired.Report{}
}

// goodRows are the logs that every row and variant accepts.
var goodRows = map[int]func(fired.Variant) (*world, fired.Report){
	1: func(fired.Variant) (*world, fired.Report) { return row1(10) },
	4: func(fired.Variant) (*world, fired.Report) { return row4(kubelet, 10.5, 10.6) },
	5: func(v fired.Variant) (*world, fired.Report) { return row5(usualRollout[v]) },
	7: row7,
}
