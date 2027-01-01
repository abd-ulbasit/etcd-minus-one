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

func FuzzReadAnswers(f *testing.F) {
	f.Add([]byte(`{"kind":"PodList","metadata":{},"items":[{"metadata":{"name":"a","uid":"u","resourceVersion":"1","annotations":{"em1/w1":""}},"status":{"phase":"Running"}}]}`))
	f.Add([]byte(`{"kind":"ConfigMapList","items":[{"metadata":{"name":"ghost","uid":"u","resourceVersion":"1"}}]}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		if pods, err := readPods(body); err == nil {
			mustBeWritten(t, func(r *record.Round) {
				r.After.Pods.Items = pods
			})
		}
		if objects, err := readObjects(body, "ghost"); err == nil {
			mustBeWritten(t, func(r *record.Round) { r.After.Objects.Items = objects })
		}
	})
}
