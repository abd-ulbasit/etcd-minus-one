package observe

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	keepObject = `{"kind":"ConfigMap","metadata":{"name":"keep","resourceVersion":"7"}}`
	// The third object is in every namespace of a real cluster and is not ours. It is written too.
	threeObjects = `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9"},"items":[
		{"metadata":{"name":"ghost","resourceVersion":"8"}},{"metadata":{"name":"keep","resourceVersion":"7"}},
		{"metadata":{"name":"kube-root-ca.crt","resourceVersion":"6"},"data":{"ca.crt":"x"}}]}`
	notFound = `{"kind":"Status","status":"Failure","message":"configmaps \"ghost\" not found","reason":"NotFound","code":404}`
	conflict = `{"kind":"Status","status":"Failure","message":"already exists","reason":"AlreadyExists","code":409}`
	deleted  = `{"kind":"Status","status":"Success","details":{"name":"ghost"}}`
	// What a real server says to the create and the first two updates of keep.
	keepMarked = `{"kind":"ConfigMap","metadata":{"name":"keep","resourceVersion":"7"},"data":{"w1":"","w2":"","w3":""}}`
)

// shown is an object without a mark, as the recording writes it.
func shown(name, version string) record.Object {
	return record.Object{Name: name, Version: version, Marks: []string{}}
}

func TestAWriteIsRecordedWithWhatWasSent(t *testing.T) {
	var sent []string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		if r.Method == http.MethodDelete {
			io.WriteString(w, deleted)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, keepMarked)
	})
	ctx := context.Background()
	for _, err := range []error{f.Create(ctx, "keep"), f.Update(ctx, "keep"), f.Update(ctx, "keep"), f.Delete(ctx, "ghost")} {
		if err != nil {
			t.Fatal(err)
		}
	}

	const path = "/api/v1/namespaces/default/configmaps"
	for i, want := range []string{"POST " + path + " {", "PATCH " + path + "/keep {", "PATCH " + path + "/keep {", "DELETE " + path + "/ghost "} {
		if !strings.HasPrefix(sent[i], want) {
			t.Errorf("request %d is %q, want it to start with %q", i, sent[i], want)
		}
	}
	// Each write adds its own mark, and an update adds to what is there.
	for i, want := range []string{`"data":{"w1":""}`, `{"data":{"w2":""}}`, `{"data":{"w3":""}}`} {
		if !strings.Contains(sent[i], want) {
			t.Errorf("request %d is %q, want %q in it", i, sent[i], want)
		}
	}
	var got []record.Write
	for _, line := range f.lines(t) {
		w := line.(record.Write)
		if w.Start <= 0 || w.End < w.Start {
			t.Errorf("times of %+v", w)
		}
		w.Start, w.End = 0, 0
		got = append(got, w)
	}
	want := []record.Write{
		{Op: "create", Name: "keep", OK: true, Version: "7", Mark: "w1"},
		{Op: "update", Name: "keep", OK: true, Version: "7", Mark: "w2"},
		{Op: "update", Name: "keep", OK: true, Version: "7", Mark: "w3"},
		{Op: "delete", Name: "ghost", OK: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestEveryFailedWriteIsRecordedAndReturned(t *testing.T) {
	cases := map[string]struct {
		handler http.HandlerFunc
		says    string
	}{
		"a refusal":           {answer(409, conflict), "409 AlreadyExists: already exists"},
		"a broken connection": {hangUp, "EOF"},
		"not an API answer":   {answer(404, "404 page not found"), "404"},
		"an empty success":    {answer(200, "{}"), "not"},
		"half an answer":      {answer(200, `{"kind":`), "unexpected end"},
		"no version":          {answer(200, `{"kind":"ConfigMap","metadata":{"name":"keep"}}`), "the answer"},
		"a redirect":          {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/x", 307) }, "307"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, c.handler)
			ctx := context.Background()
			for _, err := range []error{f.Create(ctx, "keep"), f.Update(ctx, "keep"), f.Delete(ctx, "keep")} {
				if err == nil {
					t.Error("no error returned")
				}
			}
			lines := f.lines(t)
			if len(lines) != 3 {
				t.Fatalf("lines: %+v", lines)
			}
			for _, line := range lines {
				w := line.(record.Write)
				if w.OK || w.Version != "" || !strings.Contains(w.Error, c.says) || w.End < w.Start || w.Start <= 0 {
					t.Errorf("%+v, want ok false and an error with %q", w, c.says)
				}
			}
		})
	}
}

// An answer that shows the object without this write's mark, or with a field that is no mark, does
// not confirm the write.
func TestAWriteWithoutItsMarkIsNotConfirmed(t *testing.T) {
	ctx := context.Background()
	with := func(data string) string { return strings.Replace(keepObject, `}}`, `},"data":`+data+`}`, 1) }
	for name, c := range map[string]struct{ body, says string }{
		"no data":                 {keepObject, "does not have the mark"},
		"another write":           {with(`{"w9":""}`), "does not have the mark"},
		"a field that is no mark": {with(`{"w1":"","w2":"","at":""}`), "no mark"},
		// Both objects count their marks from w1, so only the name tells them apart.
		"the other object": {strings.Replace(with(`{"w1":"","w2":""}`), `"keep"`, `"ghost"`, 1), "is about"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, answer(200, c.body))
			for _, err := range []error{f.Create(ctx, "keep"), f.Update(ctx, "keep")} {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("error %v", err)
				}
			}
			for _, line := range f.lines(t) {
				if w := line.(record.Write); w.OK || w.Version != "" {
					t.Errorf("%+v, want ok false", w)
				}
			}
		})
	}
}

// A delete that returns the object has not removed it: a finalizer may still hold it.
func TestADeleteIsConfirmedOnlyByAStatusOfSuccess(t *testing.T) {
	for name, body := range map[string]string{
		"the object, waiting": `{"kind":"ConfigMap","metadata":{"name":"keep","resourceVersion":"9",
			"deletionTimestamp":"2026-01-01T00:00:00Z","finalizers":["x/y"]}}`,
		"a status of failure": `{"kind":"Status","status":"Failure"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, answer(200, body))
			if err := f.Delete(context.Background(), "keep"); err == nil {
				t.Error("no error returned")
			}
			if w := f.lines(t)[0].(record.Write); w.OK || w.Version != "" || w.Error == "" {
				t.Errorf("%+v, want ok false", w)
			}
		})
	}
}

func TestAServerThatIsGoneLeavesNoAddressInTheFile(t *testing.T) {
	f := newFake(t, answer(200, keepObject))
	f.server.Close()
	err := f.Get(context.Background(), 1, "keep")
	a := f.lines(t)[0].(record.Answer)
	if err == nil || a.OK || !strings.Contains(a.Error, "connection refused") {
		t.Fatalf("error %v, line %+v", err, a)
	}
	if strings.Contains(a.Error, "127.0.0.1") {
		t.Errorf("the address is in the file: %q", a.Error)
	}
}

func TestARoundIsTwoGetsAndAListWithOneNumber(t *testing.T) {
	var asked []string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		switch {
		case strings.HasSuffix(r.URL.Path, "/keep"):
			io.WriteString(w, keepObject)
		case strings.HasSuffix(r.URL.Path, "/ghost"):
			w.WriteHeader(404)
			io.WriteString(w, notFound)
		default:
			io.WriteString(w, threeObjects)
		}
	})
	if err := f.Round(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	listed, err := f.List(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Anything more, such as resourceVersion=0, may be answered from a stale cache.
	const path = "GET /api/v1/namespaces/default/configmaps"
	if want := []string{path + "/keep", path + "/ghost", path, path}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
	all := record.Objects{shown("ghost", "8"), shown("keep", "7"), shown("kube-root-ca.crt", "6")}
	if want := (Listed{Version: "9", Objects: all}); !reflect.DeepEqual(listed, want) {
		t.Errorf("listed %+v, want %+v", listed, want)
	}
	var got []record.Answer
	for _, line := range f.lines(t) {
		a := line.(record.Answer)
		if a.Start <= 0 || a.End < a.Start {
			t.Errorf("times of %+v", a)
		}
		a.Start, a.End = 0, 0
		got = append(got, a)
	}
	want := []record.Answer{
		{Round: 4, How: "get", Name: "keep", OK: true, Objects: record.Objects{shown("keep", "7")}},
		{Round: 4, How: "get", Name: "ghost", OK: true, Objects: record.Objects{}},
		{Round: 4, How: "list", OK: true, Objects: all},
		{Round: 0, How: "list", OK: true, Objects: all},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// An answer we cannot read must never look like an empty one.
func TestABadAnswerIsNotAnEmptyOne(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"broken connection":        hangUp,
		"server error":             answer(500, conflict),
		"empty success":            answer(200, "{}"),
		"object without version":   answer(200, `{"kind":"ConfigMap","metadata":{"name":"keep"}}`),
		"list without version":     answer(200, `{"kind":"ConfigMapList","metadata":{},"items":[]}`),
		"list with more to come":   answer(200, `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9","continue":"x"},"items":[]}`),
		"list item without a name": answer(200, `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9"},"items":[{}]}`),
		"not found, no reason":     answer(404, `{"kind":"Status","code":404}`),
		"a data field that is no mark": func(w http.ResponseWriter, r *http.Request) {
			one := `{"kind":"ConfigMap","metadata":{"name":"keep","resourceVersion":"7"},"data":{"w1":"","w01":""}}`
			if strings.HasSuffix(r.URL.Path, "/configmaps") {
				one = `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9"},"items":[` + one + `]}`
			}
			io.WriteString(w, one)
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, handler)
			if err := f.Round(context.Background(), 1); err == nil {
				t.Error("no error returned")
			}
			lines := f.lines(t)
			if len(lines) != 3 {
				t.Fatalf("lines: %+v", lines)
			}
			for _, line := range lines {
				if a := line.(record.Answer); a.OK || a.Error == "" || len(a.Objects) != 0 {
					t.Errorf("%+v, want ok false", a)
				}
			}
		})
	}
}

func TestALineThatCannotBeWrittenIsAnError(t *testing.T) {
	f := newFake(t, answer(200, keepObject))
	if err := f.obs.End(); err != nil {
		t.Fatal(err)
	}
	if err := f.Get(context.Background(), 1, "keep"); err == nil {
		t.Error("the line was lost without an error")
	}
	if err := f.Create(context.Background(), "keep"); err == nil {
		t.Error("the line was lost without an error")
	}
}
