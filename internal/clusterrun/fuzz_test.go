package clusterrun

import (
	"io"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A line that the Writer refuses stops the whole file. So whatever the readers take, the Writer
// must take too. Each fuzz test puts what was read into a round and writes it.
func mustBeWritten(t *testing.T, change func(r *record.Round)) {
	t.Helper()
	yes := record.Asked{Start: 1, End: 1, OK: true}
	lists := record.Lists{Pods: record.PodList{Asked: yes}, Objects: record.ObjectList{Resource: record.ResourceConfigMaps, Asked: yes}}
	ghost := record.Get{Resource: record.ResourceConfigMaps, Name: "ghost", Asked: yes, Found: new(bool)}
	failed := record.Asked{Start: 1, End: 1, Error: "x"}
	r := record.Round{Start: 1, End: 1, Before: lists, After: lists, Gets: record.Gets{ghost},
		Node: record.NodeReading{Asked: failed}, Programs: record.ProgramReading{Asked: failed}}
	change(&r)
	w, err := record.NewWriter(io.Discard, record.ClusterFile, record.Run{ID: "r", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(r); err != nil {
		t.Fatal(err)
	}
}

func FuzzReadNode(f *testing.F) {
	f.Add([]byte(psJSON(append(statics(), inDefault("keep", "s-keep")))),
		[]byte(podsJSON([]sandbox{{"s-keep", "default", "keep", "w1"}, {"s-dns", "kube-system", "dns", ""}})))
	f.Add([]byte(`{"containers":[]}`), []byte(`{"items":[]}`))
	f.Add([]byte(`{}`), []byte(`{"items":[{}]}`))
	f.Fuzz(func(t *testing.T, ps, sandboxes []byte) {
		all, err := readContainers(ps)
		if err != nil {
			return
		}
		pods, err := readSandboxes(sandboxes)
		if err != nil || join(pods, all) != nil {
			return
		}
		mustBeWritten(t, func(r *record.Round) {
			r.Node = record.NodeReading{Asked: record.Asked{Start: 1, End: 1, OK: true}, Items: pods}
		})
	})
}

func FuzzReadServices(f *testing.F) {
	f.Add([]byte("Id=kubelet.service\nActiveState=active\nExecMainStartTimestamp=Fri 2027-01-01 10:00:00.000001 UTC\n"))
	f.Add([]byte("Id=minus.service\nActiveState=failed\nExecMainStartTimestamp=\n\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		services, err := readServices(data)
		if err != nil {
			return
		}
		for _, s := range services {
			one := record.StaticPod{State: record.StateRunning, Start: 1}
			mustBeWritten(t, func(r *record.Round) {
				r.Programs = record.ProgramReading{Asked: record.Asked{Start: 1, End: 1, OK: true},
					Programs: &record.Programs{APIServer: one, Etcd: one, ControllerManager: one, Scheduler: one,
						Kubelet: s, Minus: s}}
			})
		}
	})
}

func FuzzReadAnswers(f *testing.F) {
	f.Add([]byte(`{"kind":"PodList","metadata":{},"items":[{"metadata":{"name":"a","uid":"u","resourceVersion":"1","annotations":{"em1/w1":""}},"status":{"phase":"Running"}}]}`))
	f.Add([]byte(`{"kind":"ConfigMapList","items":[{"metadata":{"name":"ghost","uid":"u","resourceVersion":"1"}}]}`))
	f.Add([]byte(`{"kind":"StatefulSetList","items":[{"metadata":{"name":"web","uid":"u","resourceVersion":"1","generation":1},"spec":{"replicas":1,"template":{"metadata":{"annotations":{"em1/template":"w1"}}}},"status":{"replicas":1}}]}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		if sets, err := readObjects(body, record.ResourceStatefulSets, "web"); err == nil {
			mustBeWritten(t, func(r *record.Round) {
				r.After.Objects = record.ObjectList{Resource: record.ResourceStatefulSets, Asked: r.After.Objects.Asked, Items: sets}
				r.Before.Objects.Resource = record.ResourceStatefulSets
				r.Gets = record.Gets{{Resource: record.ResourceStatefulSets, Name: "web", Asked: r.Gets[0].Asked, Found: new(bool)}}
			})
		}
		if pods, err := readPods(body); err == nil {
			mustBeWritten(t, func(r *record.Round) {
				r.After.Pods.Items = pods
			})
		}
		if objects, err := readObjects(body, record.ResourceConfigMaps, "ghost"); err == nil {
			mustBeWritten(t, func(r *record.Round) { r.After.Objects.Items = objects })
		}
	})
}
