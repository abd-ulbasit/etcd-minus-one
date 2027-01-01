package clusterrun

// Our writes.

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Row 5 starts a second request while the first waits for its answer, so it needs to know when the
// first is under way.
func TestWriteSaysWhenItStarts(t *testing.T) {
	f := newFakeWith(t, false)
	f.life.creates = true
	w, _ := newOut(t)
	c := f.client(w)
	var order []string
	f.fault = nil
	c.http.Transport = roundTripper(func(q *http.Request) (*http.Response, error) {
		order = append(order, "sent")
		return http.DefaultTransport.RoundTrip(q)
	})
	q := record.Request{Op: record.OpCreate, Resource: record.ResourceConfigMaps, Name: "x", Mark: "w1"}
	_, err := c.write(context.Background(), q, http.MethodPost, namespace+record.ResourceConfigMaps,
		map[string]any{"kind": "ConfigMap", "metadata": map[string]any{"name": "x", "annotations": annotated("w1")}},
		func() { order = append(order, "started") })
	if err != nil || !slices.Equal(order, []string{"started", "sent"}) {
		t.Errorf("%q, %v", order, err)
	}
}

func TestWhatASuccessMustShow(t *testing.T) {
	q := record.Request{Resource: record.ResourceConfigMaps, Name: "ghost", Mark: "w1"}
	good := `{"kind":"ConfigMap","metadata":{"name":"ghost","uid":"u","resourceVersion":"7","annotations":{"em1/w1":""}}}`
	if v, err := writtenVersion(q, []byte(good)); err != nil || v != "7" {
		t.Fatalf("%q, %v", v, err)
	}
	for old, new := range map[string]string{`"ghost"`: `"other"`, `"7"`: `""`, `em1/w1`: `em1/w2`} {
		if v, err := writtenVersion(q, broken(t, good, old, new)); err == nil {
			t.Errorf("%s as %s: version %q", old, new, v)
		}
	}
}
