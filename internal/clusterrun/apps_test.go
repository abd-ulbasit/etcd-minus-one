package clusterrun

import (
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// A number that Kubernetes leaves out is 0, and an object that cannot be read is no object.
func TestTheNumbersOfAWorkload(t *testing.T) {
	list := func(item string) []byte {
		return []byte(`{"kind":"StatefulSetList","items":[{"metadata":{"name":"web","uid":"u","resourceVersion":"7",` +
			`"generation":3},` + item + `}]}`)
	}
	got, err := readObjects(list(`"spec":{"replicas":2},"status":{"observedGeneration":4,"replicas":1,"readyReplicas":5,"updatedReplicas":6}`), record.ResourceStatefulSets, "web")
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	want := record.Rollout{Wanted: 2, Generation: 3, ObservedGeneration: 4, Replicas: 1, ReadyReplicas: 5, UpdatedReplicas: 6}
	if r := got[0].Rollout; r == nil || *r != want {
		t.Errorf("%+v", r)
	}
	for _, broken := range []string{`"status":{}`, `"spec":{}`, `"spec":7,"status":{}`, `"spec":{},"status":7`} {
		if got, err := readObjects(list(broken), record.ResourceStatefulSets, "web"); err == nil {
			t.Errorf("%s: %+v", broken, got)
		}
	}
}

func TestAnUnknownResourceHasNoKind(t *testing.T) {
	if got := kindOf("secrets"); got != "" {
		t.Errorf("%q", got)
	}
}
