package situation

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The edges of the rules of the rows: two times that are the same, and a line that differs in one
// thing only.

// ourLine changes the line of our patch that has this mark.
func (w *world) ourLine(mark string, change func(*record.Request)) {
	for i, line := range w.Cluster.Lines {
		if q, ok := line.(record.Request); ok && q.Mark == mark {
			change(&q)
			w.Cluster.Lines[i] = q
			return
		}
	}
	panic("no line with the mark " + mark)
}

// alsoAnswered adds a patch of somebody else that began at this time, read web and was answered with
// the revision of our replicas patch.
func (w *world) alsoAnswered(start int64) {
	seconds := float64(start-at(0)) / 1e6
	w.req(deployments, verbPatch, "", dep, 31, seconds, seconds+0.008)
	w.Audit[len(w.Audit)-1].Start = start
	w.read(dep, 31, seconds+0.002, seconds+0.005)
}

func alsoAtOurEdge(edge func(record.Request) int64) func() (*world, fired.Report) {
	return of(5, fired.Break, func(w *world, _ *fired.Report) {
		var start int64
		w.ourLine("w3", func(q *record.Request) { start = edge(*q) })
		w.alsoAnswered(start)
	})
}

// templateRefused is a break in which etcd refused the held call and showed the revision that the
// answer of the template patch has. Another call, within the patch, is the write of that revision.
func templateRefused(w *world, _ *fired.Report) {
	w.call(putOp, dep, 27, 11.22, 11.28)
	w.message(record.DirResponse, 11.05, func(m *record.Message) {
		m.CallIn = &record.Call{CallAnswer: &record.CallAnswer{Revision: 27, Newest: 27}}
	})
	w.event(verbPatch, dep, 11).Answer.Version = "27"
	w.ourLine("w2", func(q *record.Request) { q.Version = "27" })
}

// replicasAllThroughTheHold asks for the replicas as minus got the held call and answers them as it
// let the call go.
func replicasAllThroughTheHold(w *world, _ *fired.Report) {
	e := w.event(verbPatch, dep, 11.5)
	e.Start, e.End = at(11.05), at(13.05)
	w.ourLine("w3", func(q *record.Request) { q.Start, q.End = at(11), at(13.2) })
}

// patchAsGOAnswered moves the start of the template patch to the end of the create of GO.
func patchAsGOAnswered(w *world, _ *fired.Report) {
	end := w.event(verbCreate, marker, 10).End
	w.event(verbPatch, dep, 11).Start = end
	w.ourLine("w2", func(q *record.Request) { q.Start = end })
}

var edgeCases = []rowCase{
	{"a failed patch of ours is not one of the two", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Request{Start: at(9), End: at(9.1), Who: "one",
			Op: record.OpUpdate, Resource: dep.resource, Name: dep.name, Mark: "w2", Error: "409"})
	}), nil},
	{"the delete began as GO was answered", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.event(verbDelete, web0, 12).Start = w.event(verbCreate, marker, 10).End
	}), []string{"began after GO was created"}},
	{"a refused put of web-0 at the picked revision", 1, fired.Break, of(1, fired.Break, func(w *world, _ *fired.Report) {
		w.refused(web0, 23, 11.8, 11.85)
	}), nil},
	{"asked as the create was answered", 4, fired.Break, asked(kubelet, 10.1, 10.6),
		[]string{"after its create was confirmed"}},
	{"our update of a ConfigMap web", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.ours(verbUpdate, object{record.ResourceConfigMaps, "web"}, 35, 16)
	}), nil},
	{"only an answer with the version of our patch is that patch", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.ourLine("w3", func(q *record.Request) { q.Version = "" })
		w.req(us, verbDelete, "", cm, 0, 11.5, 11.55)
		w.call(delOp, cm, 41, 11.51, 11.54)
	}), []string{"each patch of ours is one request", "0 fit"}},
	{"another answer with our revision as we sent the patch", 5, fired.Break,
		alsoAtOurEdge(func(q record.Request) int64 { return q.Start }), []string{"2 fit"}},
	{"another answer with our revision as we had the answer", 5, fired.Break,
		alsoAtOurEdge(func(q record.Request) int64 { return q.End }), []string{"2 fit"}},
	{"the first patch began as GO was answered", 5, fired.Break, of(5, fired.Break, patchAsGOAnswered),
		[]string{"the first patch began after GO was confirmed"}},
	{"a write answered as GO was asked for", 5, fired.Break, of(5, fired.Break, func(w *world, _ *fired.Report) {
		w.put(deployments, verbUpdate, "status", dep, 22, 9)
		w.event(verbUpdate, dep, 9).End = w.event(verbCreate, marker, 10).Start
	}), nil},
	{"the held call of a break was refused at the revision of the template", 5, fired.Break,
		of(5, fired.Break, templateRefused), []string{"accepted the held call in a break", "accepted false"}},
	{"a twin in which etcd accepted the held call", 5, fired.Twin,
		func() (*world, fired.Report) { return row5(usualRollout[fired.Break]) },
		[]string{"refused it in a twin", "accepted true"}},
	{"the replicas were asked and answered at the edges of the hold", 5, fired.Break,
		of(5, fired.Break, replicasAllThroughTheHold), nil},
	{"a round from the answer of ghost to the second stop", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		from := w.event(verbCreate, ghostPod, 15).End
		for i, line := range w.Cluster.Lines {
			if r, ok := line.(record.Round); ok && r.Start == at(20) {
				r.Start, r.End = from, at(30)
				w.Cluster.Lines[i] = r
			}
		}
	}), nil},
	{"a reading that ends as the first stop begins", 7, fired.Break,
		rounds(fired.Break, 5, func(r *record.Round) { r.Programs.End = at(10) }), nil},
	{"a reading from the end of the second stop to our restart", 7, fired.Break,
		rounds(fired.Break, 40, func(r *record.Round) { r.Programs.Start, r.Programs.End = at(32), at(50) }), nil},
	{"a step of ours before the restart of the API server", 7, fired.Break, of(7, fired.Break, func(w *world, _ *fired.Report) {
		w.Cluster.Lines = append(w.Cluster.Lines, record.Step{What: record.StepKubelet, Start: at(33), Ready: at(34)})
	}), nil},
}

func TestTheNodeAskedOnlyWithThisWatch(t *testing.T) {
	good := record.AuditEvent{Verb: verbWatch, User: kubelet, Resource: record.ResourceConfigMaps,
		Namespace: "default", Name: "ghost", Code: 200, Start: 5, URI: "/x?sendInitialEvents=true"}
	if first, err := firstAsked([]record.AuditEvent{good}, ghostMap); err != nil || first != 5 {
		t.Fatalf("got %d %v, want 5", first, err)
	}
	for name, change := range map[string]func(*record.AuditEvent){
		"a get":             func(e *record.AuditEvent) { e.Verb = "get" },
		"of a Pod":          func(e *record.AuditEvent) { e.Resource = record.ResourcePods },
		"another namespace": func(e *record.AuditEvent) { e.Namespace = "kube-system" },
		"another name":      func(e *record.AuditEvent) { e.Name = "other" },
	} {
		e := good
		change(&e)
		if _, err := firstAsked([]record.AuditEvent{e}, ghostMap); err == nil {
			t.Errorf("%s is taken as the node asking", name)
		}
	}
}

func TestOnlyTheReadyPodRanInARound(t *testing.T) {
	round := func(change func(*record.Get)) record.Round {
		w := newWorld()
		w.round(1, 0)
		r := w.Cluster.Lines[len(w.Cluster.Lines)-1].(record.Round)
		change(&r.Gets[0])
		return r
	}
	if !ranAndReady(round(func(*record.Get) {}), "ghost") {
		t.Fatal("the good round does not count")
	}
	for name, change := range map[string]func(*record.Get){
		"a get of a ConfigMap": func(g *record.Get) { g.Resource = record.ResourceConfigMaps },
		"a get of another Pod": func(g *record.Get) { g.Name = "other" },
		"a failed get":         func(g *record.Get) { g.OK = false },
		"a get without a Pod":  func(g *record.Get) { g.Pod = nil },
		"not Ready":            func(g *record.Get) { g.Pod.Ready = false },
	} {
		if ranAndReady(round(change), "ghost") {
			t.Errorf("%s counts", name)
		}
	}
}
