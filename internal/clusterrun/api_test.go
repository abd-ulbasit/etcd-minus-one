package clusterrun

// One request and what is read from its answer.

import (
	"context"
	"errors"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (r roundTripper) RoundTrip(q *http.Request) (*http.Response, error) { return r(q) }

// An API server may be slow for a while, and a round may take 30 seconds.
func TestARequestHas20Seconds(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	c := f.client(w)
	var limit time.Duration
	answering(c, func(q *http.Request) (int, io.Reader) {
		deadline, _ := q.Context().Deadline()
		limit = time.Until(deadline)
		return 200, strings.NewReader("{}")
	})
	c.listPods(context.Background())
	if limit < 19*time.Second || limit > 20*time.Second {
		t.Errorf("a request has %s", limit)
	}
}

// A 404 that is not a Status is a server that is still starting, not "there is no such object".
func TestA404ThatIsNoStatus(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	c := f.client(w)
	answering(c, func(*http.Request) (int, io.Reader) { return 404, strings.NewReader("404 page not found") })
	if g := c.get(context.Background(), record.ResourceConfigMaps, "ghost"); g.OK || g.Found != nil {
		t.Errorf("%+v", g)
	}
}

// An answer about another object says nothing about the one that was asked for.
func TestAGetOfAnotherObject(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	c := f.client(w)
	for resource, kind := range map[string]string{record.ResourcePods: "Pod", record.ResourceConfigMaps: "ConfigMap"} {
		other := f.object(kind, "other", nil)
		f.fault = func(_ string, w http.ResponseWriter) bool { reply(w, 200, other); return true }
		g := c.get(context.Background(), resource, "keep")
		if g.OK || g.Found != nil || !strings.Contains(g.Error, `is about "other"`) {
			t.Errorf("%+v", g)
		}
	}
}

func TestARowThatIsNotBuilt(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	config := f.client(w).config
	for _, number := range []int{5, 7} {
		config.Row.Number = number
		if _, err := New(config); err == nil || !strings.Contains(err.Error(), "is not built yet") {
			t.Errorf("row %d: %v", number, err)
		}
	}
}

// answering replaces what is behind the client: every request gets this answer.
func answering(c *Client, answer func(*http.Request) (int, io.Reader)) {
	c.http.Transport = roundTripper(func(q *http.Request) (*http.Response, error) {
		code, body := answer(q)
		return &http.Response{StatusCode: code, Body: io.NopCloser(body), Header: http.Header{}}, nil
	})
}

func TestABodyIsSaidToBeJSON(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	c := f.client(w)
	said := map[string]string{}
	answering(c, func(q *http.Request) (int, io.Reader) {
		said[q.Method] = q.Header.Get("Content-Type")
		return 200, strings.NewReader("{}")
	})
	c.ask(context.Background(), http.MethodGet, "/x", nil)
	c.ask(context.Background(), http.MethodPost, "/x", []byte("{}"))
	if said[http.MethodGet] != "" || said[http.MethodPost] != "application/json" {
		t.Errorf("%q", said)
	}
}

// ending is a body that is at its end only because we gave up.
type ending struct{ giveUp context.CancelFunc }

func (e ending) Read([]byte) (int, error) { e.giveUp(); return 0, io.EOF }

func TestAnAnswerThatEndsWhenWeGiveUp(t *testing.T) {
	f := newFakeWith(t, false)
	w, _ := newOut(t)
	c := f.client(w)
	ctx, cancel := context.WithCancel(context.Background())
	answering(c, func(*http.Request) (int, io.Reader) { return 200, ending{cancel} })
	if _, err := c.ask(ctx, http.MethodGet, "/x", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

// Only a Status is believed about what is wrong.
func TestWhatIsNoStatusIsQuoted(t *testing.T) {
	err := refusal(404, []byte(`{"kind":"Other","reason":"NotFound","message":"m"}`))
	if errors.Is(err, errNotFound) || !strings.Contains(err.Error(), `"kind":"Other"`) {
		t.Errorf("%v", err)
	}
}

func TestWhenAPodIsReady(t *testing.T) {
	for conditions, ready := range map[string]bool{
		`{"type":"Ready","status":"True"}`:  true,
		`{"type":"Ready","status":"False"}`: false,
		`{"type":"Other","status":"True"}`:  false,
	} {
		o, err := readAnswer([]byte(`{"kind":"Pod","metadata":{"name":"a","uid":"u","resourceVersion":"1"},`+
			`"status":{"phase":"Running","conditions":[`+conditions+`]}}`), "Pod")
		if err != nil {
			t.Fatal(err)
		}
		if p, err := o.pod(); err != nil || p.Ready != ready {
			t.Errorf("%s: %+v, %v", conditions, p, err)
		}
	}
}

func TestTheObjectOfTheRowIsKept(t *testing.T) {
	list := `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9"},"items":[
{"metadata":{"name":"kube-root-ca.crt","uid":"u1","resourceVersion":"1"}},
{"metadata":{"name":"ghost","uid":"u2","resourceVersion":"2"}}]}`
	objects, err := readObjects([]byte(list), record.ResourceConfigMaps, "ghost")
	if err != nil || len(objects) != 1 || objects[0].Name != "ghost" {
		t.Errorf("%+v, %v", objects, err)
	}
}

// Every kind of answer, as the lists and the gets show it.
func TestWhatAListAndAGetShow(t *testing.T) {
	f := newFakeWith(t, false)
	f.addPod("keep")
	f.maps["ghost"] = f.object("ConfigMap", "ghost", map[string]string{"em1/w1": ""})
	w, _ := newOut(t)
	c := f.client(w)
	ctx := context.Background()
	if l := c.listPods(ctx); !l.OK || len(l.Items) != 1 || !l.Items[0].Ready || l.Items[0].Marks[0] != "w1" {
		t.Errorf("%+v", l)
	}
	if l := c.listObjects(ctx); !l.OK || len(l.Items) != 1 || l.Items[0].Name != "ghost" {
		t.Errorf("%+v", l)
	}
	if g := c.get(ctx, record.ResourcePods, "keep"); g.Found == nil || !*g.Found || g.Pod == nil {
		t.Errorf("%+v", g)
	}
	if g := c.get(ctx, record.ResourcePods, "nobody"); !g.OK || g.Found == nil || *g.Found {
		t.Errorf("%+v", g)
	}
	if n := f.connections.Load(); n != 1 {
		t.Errorf("%d connections for 4 requests", n)
	}
}

// A redirect would be a second request that the file does not show.
func TestARedirectIsNotFollowed(t *testing.T) {
	f := newFakeWith(t, false)
	asked := 0
	f.fault = func(_ string, w http.ResponseWriter) bool {
		asked++
		w.Header().Set("Location", "/api/v1/namespaces/default/configmaps")
		w.WriteHeader(http.StatusTemporaryRedirect)
		return true
	}
	w, _ := newOut(t)
	c := f.client(w)
	if l := c.listPods(context.Background()); l.OK || asked != 1 {
		t.Errorf("%+v after %d requests", l.Asked, asked)
	}
}
