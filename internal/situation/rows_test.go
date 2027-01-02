package situation

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var variants = []fired.Variant{fired.Break, fired.Twin, fired.Clean}

func TestEveryGoodRowIsAccepted(t *testing.T) {
	for number, good := range goodRows {
		for _, variant := range variants {
			w, report := good(variant)
			list, err := Check(w.Files, rowOf(number), variant, report)
			if err != nil || len(list) == 0 {
				t.Errorf("row %d, %s: %d writes, %v", number, variant, len(list), err)
			}
		}
	}
}

// rowCase is a good run with one thing changed. No words mean it is still accepted.
type rowCase struct {
	name    string
	row     int
	variant fired.Variant
	make    func() (*world, fired.Report)
	want    []string
}

func of(row int, variant fired.Variant, change func(*world, *fired.Report)) func() (*world, fired.Report) {
	return func() (*world, fired.Report) {
		w, report := goodRows[row](variant)
		change(w, &report)
		return w, report
	}
}

func picked(revision int64) func() (*world, fired.Report) {
	return of(1, fired.Break, func(_ *world, r *fired.Report) { r.Revision = revision })
}

func deleteEvent(change func(*record.AuditEvent)) func() (*world, fired.Report) {
	return of(1, fired.Break, func(w *world, _ *fired.Report) { change(w.event(verbDelete, web0, 12)) })
}

var row1Cases = []rowCase{
	{"the picked revision is a write before", 1, fired.Break, picked(22),
		[]string{"a delete of web-0 was answered with the picked revision", "pods web-0, revision 22"}},
	{"the picked revision is a write after", 1, fired.Break, picked(24), []string{"answered with the picked revision", "revision 24"}},
	{"the picked revision is the put before the removal", 1, fired.Break, picked(25),
		[]string{"answered with the picked revision", "revision 25"}},
	{"the picked revision is the removal", 1, fired.Break, picked(26), []string{"no put at revision 26"}},
	{"the answer has the version and no deletion time", 1, fired.Break,
		deleteEvent(func(e *record.AuditEvent) { e.Answer.Deleted = 0 }), []string{"has a deletion time", "revision 23"}},
	{"the delete was refused", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		e := w.event(verbDelete, web0, 12)
		e.Code, e.Answer = 409, nil
		w.req(kubelet, verbPatch, "status", web0, 23, 12, 12.1)
	}), []string{"a delete of web-0 was answered with the picked revision", "revision 23"}},
	{"the delete was answered with 202", 1, fired.Break,
		deleteEvent(func(e *record.AuditEvent) { e.Code = 202 }), []string{"answered with code 200"}},
	{"the delete began before GO was created", 1, fired.Break,
		func() (*world, fired.Report) { return row1(12.05) }, []string{"began after GO was created", "GO at 13"}},
	{"a second delete that read the key", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.req(kubelet, verbDelete, "", web0, 23, 12.01, 12.3)
		w.read(web0, 23, 12.2, 12.25)
	}), nil},
	{"a patch is answered with the picked revision too", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.req(kubelet, verbPatch, "status", web0, 23, 12.01, 12.3)
		// The delete read the key, so it is the patch that wrote.
		w.read(web0, 23, 12.001, 12.005)
	}), []string{"the write of a delete", "the patch of pods web-0"}},
	{"a patch that read the picked revision is refused too", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.req(kubelet, verbPatch, "status", web0, 23, 12.01, 12.3)
		w.read(web0, 23, 12.2, 12.25)
	}), []string{"the write of a delete", "the patch of pods web-0"}},
	{"the delete began while GO was being created", 1, fired.Break,
		func() (*world, fired.Report) { return row1(11.95) }, []string{"began after GO was created", "GO at 1304999"}},
	{"GO was created twice", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.put(us, verbCreate, "", marker, 27, 10.3)
	}), []string{"configmaps go was created once", "2 confirmed creates"}},
	{"GO was not created", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.dropEvent(verbCreate, marker, 10)
		w.dropCall(putOp, marker, 20)
		w.Cluster.Lines = slices.DeleteFunc(w.Cluster.Lines, func(l record.ClusterLine) bool {
			q, ok := l.(record.Request)
			return ok && q.Name == "go"
		})
	}), []string{"configmaps go was created once", "0 confirmed creates"}},
	{"etcd was stopped", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Outage{What: record.WhatCopy, Start: at(1), Ready: at(2)})
	}), []string{"etcd is stopped as the row says", `"copy"`}},
}

func asked(user string, t, status float64) func() (*world, fired.Report) {
	return func() (*world, fired.Report) { return row4(user, t, status) }
}

var row4Cases = []rowCase{
	{"asked half a second before", 4, fired.Break, asked(kubelet, 11.5, 10.6), nil},
	{"asked 0.4 seconds before the release", 4, fired.Break, asked(kubelet, 11.6, 10.6),
		[]string{"at least half a second before", "configmaps ghost", "revision 30 left at 13000000"}},
	{"the twin asked 0.4 seconds before", 4, fired.Twin, asked(kubelet, 11.6, 10.6), []string{"half a second before"}},
	{"asked after the release", 4, fired.Break, asked(kubelet, 12.1, 10.6), []string{"half a second before"}},
	{"somebody else asked", 4, fired.Break, asked("system:apiserver", 10.5, 10.6),
		[]string{"with its first contents", "no such watch of a node", "system:apiserver"}},
	{"asked in time, the status of reader came late", 4, fired.Break, asked(kubelet, 10.5, 20), nil},
	{"the status came early and the question late", 4, fired.Break, asked(kubelet, 11.9, 10.4),
		[]string{"half a second before"}},
	{"asked before the create was confirmed", 4, fired.Break, asked(kubelet, 10.05, 10.6),
		[]string{"after its create was confirmed", "asked at 11050000"}},
	{"the watch asked for no first contents", 4, fired.Break, of(4, fired.Break, func(w *world, _ *fired.Report) {
		for i := range w.Audit {
			if w.Audit[i].Name == "ghost" {
				w.Audit[i].URI = "/api/v1/namespaces/default/configmaps?watch=true"
			}
		}
	}), []string{"with its first contents"}},
	{"minus never let it go", 4, fired.Break, of(4, fired.Break, func(_ *world, r *fired.Report) { r.Got = nil }),
		[]string{"no watch was sent it"}},
	{"a clean run needs no release", 4, fired.Clean, of(4, fired.Clean, func(_ *world, r *fired.Report) { r.Got = nil }), nil},
	{"a clean run in which nobody asked", 4, fired.Clean, asked(us, 10.5, 10.6), []string{"with its first contents"}},
	{"the node's watch was refused", 4, fired.Break, of(4, fired.Break, func(w *world, _ *fired.Report) {
		for i := range w.Audit {
			if w.Audit[i].Verb == verbWatch && w.Audit[i].Name == "ghost" {
				w.Audit[i].Code = 403
			}
		}
	}), []string{"with its first contents", "no such watch of a node"}},
	{"the create of ghost has no write, and the node asked late", 4, fired.Break, createWithoutWrite(12.1),
		[]string{"a create always has a write of its own", "configmaps ghost"}},
	{"the create of ghost has no write", 4, fired.Break, createWithoutWrite(10.5),
		[]string{"a create always has a write of its own", "configmaps ghost"}},
	{"ghost was not created", 4, fired.Break, of(4, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbCreate, ghostMap, 10).Verb = verbUpdate
	}), []string{"configmaps ghost was created once"}},
}

// createWithoutWrite is row 4 with a create of ghost that only read what an earlier patch wrote.
func createWithoutWrite(askedAt float64) func() (*world, fired.Report) {
	return func() (*world, fired.Report) {
		w, report := row4(kubelet, askedAt, 10.6)
		w.put(us, verbPatch, "", ghostMap, 29, 9)
		w.dropCall(putOp, ghostMap, 30)
		w.event(verbCreate, ghostMap, 10).Answer = &record.AuditAnswer{Name: "ghost", Version: "29"}
		w.read(ghostMap, 29, 10.02, 10.08)
		w.Cluster.Lines = slices.DeleteFunc(w.Cluster.Lines, func(l record.ClusterLine) bool {
			q, ok := l.(record.Request)
			return ok && q.Name == "ghost"
		})
		return w, report
	}
}

func patched(variant fired.Variant, change func(*rollout)) func() (*world, fired.Report) {
	return func() (*world, fired.Report) {
		p := usualRollout[variant]
		change(&p)
		return row5(p)
	}
}

// controllerHeld makes the held write that of the Deployment controller, whose request is around
// it. Our template patch, as long as before, is written after it.
func controllerHeld(w *world, _ *fired.Report) {
	e := w.event(verbPatch, dep, 11)
	e.Answer.Version, e.End = "33", at(13.3)
	w.req(deployments, verbUpdate, "", dep, 32, 11.02, 13.12)
	w.call(putOp, dep, 33, 13.2, 13.25)
	for i, line := range w.Cluster.Lines {
		if q, ok := line.(record.Request); ok && q.Mark == "w2" {
			q.Version, q.End = "33", at(13.35)
			w.Cluster.Lines[i] = q
		}
	}
}

var row5Cases = []rowCase{
	{"the held call is one of the Deployment controller", 5, fired.Break, of(5, fired.Break, controllerHeld),
		[]string{"wrote the template alone", "update of deployments web"}},
	{"a failed update of the controller holds the held call too", 5, fired.Twin, of(5, fired.Twin, func(w *world, _ *fired.Report) {
		w.req(deployments, verbUpdate, "status", dep, 0, 11.02, 13.12)
		w.event(verbUpdate, dep, 11.02).Code = 409
	}), []string{"wrote the template alone", "code 409"}},
	{"the held call began before the template patch", 5, fired.Twin, patched(fired.Twin, func(p *rollout) { p.held = 10.9 }),
		[]string{"wrote the template: deployments web", "is not in the patch"}},
	{"the second patch after the release", 5, fired.Break, patched(fired.Break, func(p *rollout) { p.replicasAt = 13.06 }),
		[]string{"during the hold", "deployments web, revision 31"}},
	{"the second patch before the hold", 5, fired.Twin, patched(fired.Twin, func(p *rollout) { p.held = 11.55 }),
		[]string{"during the hold"}},
	{"a write between GO and the patches", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.put(deployments, verbUpdate, "status", dep, 27, 10.5)
	}), []string{"nobody wrote deployments web between GO and the first patch", "revision 27"}},
	{"a write between GO and the patches of a clean run", 5, fired.Clean, of(5, fired.Clean, func(w *world, _ *fired.Report) {
		w.put(deployments, verbUpdate, "status", dep, 27, 10.5)
	}), []string{"between GO and the first patch"}},
	{"a write before GO", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.put(deployments, verbUpdate, "status", dep, 22, 9)
	}), nil},
	{"the patches of a clean run 0.4 seconds apart", 5, fired.Clean, patched(fired.Clean, func(p *rollout) { p.replicasAt = 11.4 }),
		[]string{"half a second apart"}},
	{"the patches of a clean run two seconds apart", 5, fired.Clean,
		patched(fired.Clean, func(p *rollout) { p.replicasAt = 13 }), nil},
	{"the patches of a clean run half a second apart", 5, fired.Clean,
		patched(fired.Clean, func(p *rollout) { p.replicasAt = 11.5 }), nil},
	{"GO came after the patches of a break", 5, fired.Break, patched(fired.Break, func(p *rollout) { p.goAt = 14 }),
		[]string{"the first patch began after GO was confirmed", "deployments web", "GO at 15100000"}},
	{"GO came after the patches of a twin", 5, fired.Twin, patched(fired.Twin, func(p *rollout) { p.goAt = 14 }),
		[]string{"the first patch began after GO was confirmed"}},
	{"GO came after the patches of a clean run", 5, fired.Clean, patched(fired.Clean, func(p *rollout) { p.goAt = 14 }),
		[]string{"the first patch began after GO was confirmed"}},
	{"the first patch began while GO was being created", 5, fired.Break,
		patched(fired.Break, func(p *rollout) { p.goAt = 10.95 }), []string{"the first patch began after GO was confirmed"}},
	{"the replicas were confirmed after the release", 5, fired.Break, patched(fired.Break, func(p *rollout) { p.replicasAt = 12.97 }),
		[]string{"during the hold", "deployments web, revision 31"}},
	{"a write under way when GO was asked for", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.put(deployments, verbUpdate, "status", dep, 22, 9.95)
	}), []string{"between GO and the first patch", "revision 22"}},
	{"no call was held", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.message(record.DirRequest, 11.05, func(m *record.Message) { m.Did = "" })
	}), []string{"minus held one call of deployments web: 0 are marked"}},
	{"the held call of a twin was accepted", 5, fired.Twin, of(5, fired.Twin, func(w *world, _ *fired.Report) {
		w.message(record.DirResponse, 11.05, func(m *record.Message) {
			m.CallIn = &record.Call{CallAnswer: &record.CallAnswer{Revision: 28, Accepted: true}}
		})
		w.req(us, verbUpdate, "status", dep, 28, 11.04, 13.1)
		w.event(verbUpdate, dep, 11.04).Name = "web"
		w.event(verbPatch, dep, 11).Start = at(11.03)
		w.event(verbPatch, dep, 11.03).End = at(13.15)
	}), []string{"wrote the template"}},
	{"the held call of a break was refused", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.message(record.DirResponse, 11.05, func(m *record.Message) {
			m.CallIn = &record.Call{CallAnswer: &record.CallAnswer{Revision: 31, Newest: 31}}
		})
		w.call(putOp, dep, 32, 13.11, 13.13)
	}), []string{"accepted the held call in a break", "accepted false"}},
	{"one of our patches is missing", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.Cluster.Lines = slices.DeleteFunc(w.Cluster.Lines, func(l record.ClusterLine) bool {
			q, ok := l.(record.Request)
			return ok && q.Mark == "w3"
		})
	}), []string{"two patches of deployments web were confirmed", "1 with the mark and 0 without"}},
	{"a patch of ours fits two requests", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.req(us, verbPatch, "", dep, 31, 11.5, 11.7)
		w.read(dep, 31, 11.65, 11.68)
	}), []string{"each patch of ours is one request", "2 fit", "revision 31"}},
	{"GO was not created", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbCreate, marker, 10).Verb = verbUpdate
	}), []string{"configmaps go was created once"}},
}

// rounds changes every round that starts at t.
func rounds(variant fired.Variant, t float64, change func(*record.Round)) func() (*world, fired.Report) {
	return of(7, variant, func(w *world, _ *fired.Report) {
		for i, line := range w.Cluster.Lines {
			if r, ok := line.(record.Round); ok && r.Start == at(t) {
				change(&r)
				w.Cluster.Lines[i] = r
			}
		}
	})
}

var noRound = "a round has pods ghost running on the node and Ready"

// counted is row 7 with count created and updated at other times.
func counted(variant fired.Variant, createdAt float64, updatedAt ...float64) func() (*world, fired.Report) {
	return func() (*world, fired.Report) { return row7Count(variant, createdAt, updatedAt...) }
}

// A copy that was taken after the updates has them all: etcd still goes back behind ghost, and the
// run shows nothing about count.
var countCases = []rowCase{
	{"an update before the first stop", 7, fired.Break, counted(fired.Break, 6, 8, 13, 13.5, 14, 14.5),
		[]string{"only by updates after the first stop", "the patch of configmaps count at 9000000", "not between 13000000 and 16000000"}},
	{"all updates before the copy", 7, fired.Twin, counted(fired.Twin, 6, 7, 7.5, 8, 8.5, 9),
		[]string{"the patch of configmaps count at 8000000"}},
	{"an update during the first stop", 7, fired.Break, counted(fired.Break, 6, 11, 13, 13.5, 14, 14.5),
		[]string{"the patch of configmaps count at 12000000"}},
	// etcd may have taken it before it stopped, and then the copy has it.
	{"an update that began in the first stop and ended after it", 7, fired.Break, counted(fired.Break, 6, 11.95, 13, 13.5, 14, 14.5),
		[]string{"the patch of configmaps count at 12950000"}},
	{"an update after ghost", 7, fired.Break, counted(fired.Break, 6, 12.5, 13, 13.5, 14, 16),
		[]string{"the patch of configmaps count at 17000000"}},
	{"an update that ends after ghost was asked for", 7, fired.Twin, counted(fired.Twin, 6, 12.5, 13, 13.5, 14, 14.95),
		[]string{"the patch of configmaps count at 15950000"}},
	{"updates from the end of the stop until ghost", 7, fired.Break, counted(fired.Break, 6, 12, 13, 13.5, 14, 14.9), nil},
	{"an update is missing", 7, fired.Break, counted(fired.Break, 6, 12.5, 13, 13.5, 14),
		[]string{"configmaps count is updated 5 times before the create of pods ghost", "the audit log has 4"}},
	{"an update too many", 7, fired.Twin, counted(fired.Twin, 6, 12.5, 13, 13.5, 14, 14.25, 14.5),
		[]string{"the audit log has 6"}},
	{"a delete in place of an update", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbPatch, countMap, 14.5).Verb = verbDelete
	}), []string{"only by updates", "the delete of configmaps count"}},
	{"an update that was refused is none", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		w.req(us, verbPatch, "", countMap, 0, 8, 8.1)
		w.Audit[len(w.Audit)-1].Code = 409
	}), nil},
	{"count was created after the first stop", 7, fired.Break, counted(fired.Break, 12.2, 12.5, 13, 13.5, 14, 14.5),
		[]string{"configmaps count was there before the first stop", "created at 13299999, the stop at 11000000"}},
	{"count was created as the first stop began", 7, fired.Twin, counted(fired.Twin, 9.9, 12.5, 13, 13.5, 14, 14.5),
		[]string{"configmaps count was there before the first stop", "created at 11000000"}},
	{"count was created just before the first stop", 7, fired.Twin, counted(fired.Twin, 9.8, 12.5, 13, 13.5, 14, 14.5), nil},
	{"count was not created", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbCreate, countMap, 6).Verb = verbUpdate
	}), []string{"configmaps count was created once"}},
	// A clean run has no stop: the updates lie between the two creates.
	{"a clean run with updates before its first stop would be", 7, fired.Clean,
		counted(fired.Clean, 6, 6.1, 8, 11, 14, 14.9), nil},
	{"a clean run with an update before count was created", 7, fired.Clean,
		counted(fired.Clean, 6, 5.5, 13, 13.5, 14, 14.5), []string{"the patch of configmaps count at 6500000"}},
	{"a clean run with an update after ghost", 7, fired.Clean, counted(fired.Clean, 6, 12.5, 13, 13.5, 14, 16),
		[]string{"the patch of configmaps count at 17000000", "not between 7100000 and 16000000"}},
	{"a clean run with an update too few", 7, fired.Clean, counted(fired.Clean, 6, 12.5, 13, 13.5, 14),
		[]string{"the audit log has 4"}},
}

var row7Cases = []rowCase{
	{"ghost ran and was not Ready", 7, fired.Break, rounds(fired.Break, 20, func(r *record.Round) { r.Gets[0].Pod.Ready = false }),
		[]string{noRound, "revision 30"}},
	{"ghost was Ready and did not run", 7, fired.Break, rounds(fired.Break, 20, func(r *record.Round) {
		r.Node.Items[0].Containers[0].State = record.StateExited
	}), []string{noRound}},
	{"another Pod of the name runs", 7, fired.Break, rounds(fired.Break, 20, func(r *record.Round) { r.Node.Items[0].UID = "old" }),
		[]string{noRound}},
	{"the node was not read", 7, fired.Twin, rounds(fired.Twin, 20, func(r *record.Round) { r.Node.OK = false }),
		[]string{noRound}},
	{"ghost ran after the second stop alone", 7, fired.Break, rounds(fired.Break, 20, func(r *record.Round) {
		r.Start, r.End = at(35), at(35.5)
	}), []string{noRound, "between 16"}},
	{"the API server has a new attempt", 7, fired.Break, rounds(fired.Break, 40, func(r *record.Round) {
		r.Programs.Programs = &record.Programs{APIServer: record.StaticPod{Attempt: 1, Start: at(31)}}
	}), []string{"no outage restarted the API server", "attempt 1 from 32000000"}},
	{"no reading before the first stop", 7, fired.Break, rounds(fired.Break, 5, func(r *record.Round) { r.Programs.OK = false }),
		[]string{"the API server was read", "before false, after true"}},
	{"no reading after the second stop", 7, fired.Twin, rounds(fired.Twin, 40, func(r *record.Round) { r.Programs.OK = false }),
		[]string{"before true, after false"}},
	{"a clean run with a new attempt", 7, fired.Clean, rounds(fired.Clean, 40, func(r *record.Round) {
		r.Programs.Programs = &record.Programs{APIServer: record.StaticPod{Attempt: 1, Start: at(31)}}
	}), []string{"no outage restarted the API server"}},
	{"a clean run in which ghost was never Ready before our restart", 7, fired.Clean, of(7, fired.Clean, func(w *world, _ *fired.Report) {
		for _, line := range w.Cluster.Lines {
			if r, ok := line.(record.Round); ok && r.Start < at(50) {
				r.Gets[0].Pod.Ready = false
			}
		}
	}), []string{noRound}},
	{"the API server was made anew with the same attempt", 7, fired.Break, rounds(fired.Break, 40, func(r *record.Round) {
		r.Programs.Programs = &record.Programs{APIServer: record.StaticPod{Attempt: 0, Start: at(31)}}
	}), []string{"no outage restarted the API server", "attempt 0 from 32000000"}},
	{"the round reaches into the second stop", 7, fired.Break, rounds(fired.Break, 20, func(r *record.Round) {
		r.Start, r.End = at(29.8), at(30.3)
	}), []string{noRound}},
	{"a twin with the outages of a break", 7, fired.Twin, func() (*world, fired.Report) { return row7(fired.Break) },
		[]string{"etcd is stopped as the row says", "twin wants"}},
	{"a break without outages", 7, fired.Break, func() (*world, fired.Report) { return row7(fired.Clean) },
		[]string{"etcd is stopped as the row says"}},
	{"ghost was not created", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbCreate, ghostPod, 15).Verb = verbUpdate
	}), []string{"pods ghost was created once"}},
}

// The two plants of any row, on each row.
func anyRowCases() []rowCase {
	var all []rowCase
	for number := range goodRows {
		all = append(all,
			rowCase{"an audit log that begins too late", number, fired.Break, of(number, fired.Break, func(w *world, _ *fired.Report) {
				w.Audit = w.Audit[2:]
			}), []string{"from before the create of keep"}},
			rowCase{"empty logs", number, fired.Break, of(number, fired.Break, func(w *world, _ *fired.Report) {
				w.Audit, w.Log.Lines = nil, nil
			}), []string{"no confirmed create of pods keep"}})
	}
	return all
}

func allRowCases() []rowCase {
	return slices.Concat(row1Cases, row4Cases, row5Cases, row7Cases, countCases, edgeCases, anyRowCases())
}

func TestTheRowsRefuse(t *testing.T) {
	for _, c := range allRowCases() {
		t.Run(c.name, func(t *testing.T) {
			w, report := c.make()
			_, err := Check(w.Files, rowOf(c.row), c.variant, report)
			refusedWith(t, err, c.want...)
		})
	}
}

func TestTheOrderOfTheLinesDoesNotCountForARow(t *testing.T) {
	const runs, seed = 100, 20270102
	t.Logf("seed %d, %d orders of each case", seed, runs)
	r := rand.New(rand.NewPCG(seed, 0))
	for _, c := range allRowCases() {
		if c.name == "an audit log that begins too late" {
			continue // about a place in the file
		}
		w, report := c.make()
		list, err := Check(w.Files, rowOf(c.row), c.variant, report)
		for i := range runs {
			shuffle(r, &w.Files)
			again, refused := Check(w.Files, rowOf(c.row), c.variant, report)
			if text(refused) != text(err) || !reflect.DeepEqual(sorted(again), sorted(list)) {
				t.Fatalf("row %d, %s, order %d: got %v, before %v", c.row, c.name, i, refused, err)
			}
		}
	}
}

func TestWhatCheckCannotDo(t *testing.T) {
	w, report := row1(10)
	_, err := Check(w.Files, rowOf(1), "other", report)
	refusedWith(t, err, "want break, twin or clean")
	row := rowOf(1)
	row.Number = 2
	_, err = Check(w.Files, row, fired.Break, report)
	refusedWith(t, err, "no rule for this row")
	row = rowOf(7)
	row.Pods = row.Pods[:1]
	w, report = row7(fired.Break)
	_, err = Check(w.Files, row, fired.Break, report)
	refusedWith(t, err, "no Pod beside keep")
}
