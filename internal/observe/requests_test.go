package observe

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	keepObject = `{"kind":"ConfigMap","metadata":{"name":"keep","resourceVersion":"7"}}`
	twoObjects = `{"kind":"ConfigMapList","metadata":{"resourceVersion":"9"},"items":[
		{"metadata":{"name":"ghost","resourceVersion":"8"}},{"metadata":{"name":"keep","resourceVersion":"7"}}]}`
	notFound = `{"kind":"Status","status":"Failure","message":"configmaps \"ghost\" not found","reason":"NotFound","code":404}`
	conflict = `{"kind":"Status","status":"Failure","message":"already exists","reason":"AlreadyExists","code":409}`
	deleted  = `{"kind":"Status","status":"Success","details":{"name":"ghost"}}`
)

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
		io.WriteString(w, keepObject)
	})
	ctx := context.Background()
	for _, err := range []error{f.Create(ctx, "keep"), f.Update(ctx, "keep"), f.Update(ctx, "keep"), f.Delete(ctx, "ghost")} {
		if err != nil {
			t.Fatal(err)
		}
	}

	const path = "/api/v1/namespaces/default/configmaps"
	for i, want := range []string{"POST " + path + " {", "PUT " + path + "/keep {", "PUT " + path + "/keep {", "DELETE " + path + "/ghost "} {
		if !strings.HasPrefix(sent[i], want) {
			t.Errorf("request %d is %q, want it to start with %q", i, sent[i], want)
		}
	}
	// An update that changes nothing gets no new version, so no two may send the same.
	if sent[1] == sent[2] {
		t.Errorf("two updates sent the same: %q", sent[1])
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
		{Op: "create", Name: "keep", OK: true, Version: "7"},
		{Op: "update", Name: "keep", OK: true, Version: "7"},
		{Op: "update", Name: "keep", OK: true, Version: "7"},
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
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/keep"):
			io.WriteString(w, keepObject)
		case strings.HasSuffix(r.URL.Path, "/ghost"):
			w.WriteHeader(404)
			io.WriteString(w, notFound)
		default:
			io.WriteString(w, twoObjects)
		}
	})
	if err := f.Round(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	listed, err := f.List(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	both := record.Objects{{Name: "ghost", Version: "8"}, {Name: "keep", Version: "7"}}
	if want := (Listed{Version: "9", Objects: both}); !reflect.DeepEqual(listed, want) {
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
		{Round: 4, How: "get", Name: "keep", OK: true, Objects: record.Objects{{Name: "keep", Version: "7"}}},
		{Round: 4, How: "get", Name: "ghost", OK: true, Objects: record.Objects{}},
		{Round: 4, How: "list", OK: true, Objects: both},
		{Round: 0, How: "list", OK: true, Objects: both},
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

func TestNewSaysWhichFileItCouldNotRead(t *testing.T) {
	good := writePKI(t, newFake(t, hangUp).server)
	for name, config := range map[string]Config{
		"ca.crt":     {Server: "https://x", PKI: t.TempDir()},
		"a bad URL":  {Server: "x", PKI: good},
		"plain http": {Server: "http://x", PKI: good},
	} {
		if _, err := New(config); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// start is taken before the request is sent, end after the whole answer is read.
func TestTheTimesAreAroundTheWholeAnswer(t *testing.T) {
	var clock record.Clock
	var received, sentAll int64
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		received = clock.Now()
		io.WriteString(w, keepObject[:10])
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		sentAll = clock.Now()
		io.WriteString(w, keepObject[10:])
	})
	clock = f.config.Clock
	if err := f.Get(context.Background(), 1, "keep"); err != nil {
		t.Fatal(err)
	}
	a := f.lines(t)[0].(record.Answer)
	if a.Start > received || a.End < sentAll {
		t.Errorf("line %d to %d, but the server got it at %d and finished at %d", a.Start, a.End, received, sentAll)
	}
}

// A server that never answers must not stall the rounds.
func TestARequestGivesUp(t *testing.T) {
	f := newFake(t, stream("", stayOpen))
	if f.timeout != 10*time.Second {
		t.Errorf("timeout %v", f.timeout)
	}
	f.timeout = 100 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- f.Get(context.Background(), 1, "keep") }()
	if err := wait(t, done); err == nil {
		t.Fatal("no error")
	}
	if a := f.lines(t)[0].(record.Answer); a.OK || !strings.Contains(a.Error, "deadline") {
		t.Errorf("%+v", a)
	}
}
