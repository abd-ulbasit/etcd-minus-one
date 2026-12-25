package observe

import (
	"context"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func event(kind, name, version string) string {
	return `{"type":"` + kind + `","object":{"kind":"ConfigMap","metadata":{"name":"` + name + `","resourceVersion":"` + version + `"}}}` + "\n"
}

const gone = `{"type":"ERROR","object":{"kind":"Status","code":410,"reason":"Expired","message":"too old"}}` + "\n"

// stream sends the body, then ends the answer in the given way.
func stream(body string, then func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
		w.(http.Flusher).Flush()
		then(w, r)
	}
}

func end(http.ResponseWriter, *http.Request) {}

func stayOpen(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

var from = Listed{Version: "9", Objects: record.Objects{{Name: "keep", Version: "7", Marks: []string{"w1"}}}}

// wait fails instead of hanging when a watch never ends.
func wait(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the watch did not end")
		return nil
	}
}

// awaitText waits until the file holds the text.
func awaitText(t *testing.T, path, text string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), text) {
			return
		}
	}
	t.Fatalf("%s never held %s", path, text)
}

// watched strips the times, after checking that they do not go back.
func watched(t *testing.T, lines []record.ObservationLine) []record.Watch {
	t.Helper()
	var got []record.Watch
	var last int64
	for _, line := range lines {
		w := line.(record.Watch)
		if w.T <= 0 || w.T < last {
			t.Errorf("time of %+v", w)
		}
		last, w.T = w.T, 0
		got = append(got, w)
	}
	return got
}

func TestEveryEventOfAWatchIsALine(t *testing.T) {
	var asked string
	body := event("ADDED", "ghost", "10") + event("MODIFIED", "keep", "11") + event("DELETED", "ghost", "12") +
		event("MODIFIED", "kube-root-ca.crt", "13") + event("BOOKMARK", "", "14") + gone
	calls := 0
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		asked = r.URL.RequestURI()
		stream(body, end)(w, r)
	})
	done, err := f.Watch(context.Background(), 2, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	const uri = "/api/v1/namespaces/default/configmaps?allowWatchBookmarks=true&resourceVersion=9&watch=true"
	if asked != uri {
		t.Errorf("asked %q, want %q", asked, uri)
	}
	want := []record.Watch{
		{Watch: 2, Type: "OPEN", Version: "9", Objects: from.Objects},
		{Watch: 2, Type: "ADDED", Name: "ghost", Version: "10"},
		{Watch: 2, Type: "MODIFIED", Name: "keep", Version: "11"},
		{Watch: 2, Type: "DELETED", Name: "ghost", Version: "12"},
		{Watch: 2, Type: "MODIFIED", Name: "kube-root-ca.crt", Version: "13"},
		{Watch: 2, Type: "BOOKMARK", Version: "14"},
		{Watch: 2, Type: "ERROR"},
		{Watch: 2, Type: "CLOSED"},
	}
	if got := watched(t, f.lines(t)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if calls != 1 {
		t.Errorf("%d requests: a watch must never reopen by itself", calls)
	}
}

// A line has the time at which its event arrived, not the time at which we began to wait for it.
// Otherwise a change that came very late would look early.
func TestTheTimeOfAnEventIsWhenItArrived(t *testing.T) {
	second, finish := make(chan struct{}), make(chan struct{})
	f := newFake(t, stream(event("ADDED", "keep", "10"), func(w http.ResponseWriter, r *http.Request) {
		<-second
		stream(event("MODIFIED", "keep", "11"), func(http.ResponseWriter, *http.Request) { <-finish })(w, r)
	}))
	done, err := f.Watch(context.Background(), 1, from)
	if err != nil {
		t.Fatal(err)
	}
	// later lets the client wait for a while, and then lets the server go on.
	later := func(seen string, release chan struct{}) int64 {
		awaitText(t, f.obsPath, seen)
		time.Sleep(50 * time.Millisecond)
		now := f.config.Clock.Now()
		close(release)
		return now
	}
	sent := later(`"type":"ADDED"`, second)
	ended := later(`"type":"MODIFIED"`, finish)
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	lines := f.lines(t) // OPEN, ADDED, MODIFIED, CLOSED
	if got := lines[2].(record.Watch); got.T < sent {
		t.Errorf("%+v, but the event was sent after %d", got, sent)
	}
	if got := lines[3].(record.Watch); got.T < ended {
		t.Errorf("%+v, but the answer ended after %d", got, ended)
	}
}

// The judge asks whether a watch was open before the next write. A time from before the server
// answered would say so too early.
func TestTheTimeOfOpenIsWhenTheWatchWasOpen(t *testing.T) {
	var f *fake
	var answered atomic.Int64
	f = newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(10 * time.Millisecond) // so that a time taken before the request is surely older
		answered.Store(f.config.Clock.Now())
		w.(http.Flusher).Flush()
	})
	done, err := f.Watch(context.Background(), 3, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if open := f.lines(t)[0].(record.Watch); open.T < answered.Load() {
		t.Errorf("%+v, but the server answered only at %d", open, answered.Load())
	}
}

func TestAWatchThatBreaksOrIsStoppedIsClosed(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"connection lost":            stream(event("ADDED", "keep", "10"), hangUp),
		"connection lost mid-event":  stream(event("ADDED", "keep", "10")+`{"type":"MODI`, hangUp),
		"answer ends in half a line": stream(event("ADDED", "keep", "10")+`{"type":"MODI`, end),
		"stopped by the caller":      stream(event("ADDED", "keep", "10"), stayOpen),
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, handler)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done, err := f.Watch(ctx, 1, Listed{Version: "9", Objects: record.Objects{}})
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(name, "stopped") {
				awaitText(t, f.obsPath, `"type":"ADDED"`)
				cancel()
			}
			if err := wait(t, done); err != nil {
				t.Fatal(err)
			}
			var types []string
			for _, w := range watched(t, f.lines(t)) {
				types = append(types, w.Type)
			}
			if want := []string{"OPEN", "ADDED", "CLOSED"}; !reflect.DeepEqual(types, want) {
				t.Errorf("got %v, want %v", types, want)
			}
		})
	}
}

// What cannot be written must stop the file for good: no end line, so the run is never judged.
func TestAnEventThatCannotBeWrittenStopsTheFile(t *testing.T) {
	cases := map[string]string{
		"not JSON":                "nonsense\n",
		"not an object":           "[1]\n",
		"unknown type":            event("RENAMED", "keep", "10"),
		"a type of our own":       event("CLOSED", "keep", "10"),
		"added, no version":       event("ADDED", "keep", ""),
		"modified, no name":       event("MODIFIED", "", "10"),
		"bookmark, no version":    event("BOOKMARK", "", ""),
		"no type":                 `{"object":{}}` + "\n",
		"a field that is no mark": strings.Replace(event("MODIFIED", "keep", "10"), `}}}`, `},"data":{"at":"1"}}}`, 1),
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, stream(bad+event("ADDED", "ghost", "11"), stayOpen))
			done, err := f.Watch(context.Background(), 1, from)
			if err != nil {
				t.Fatal(err)
			}
			if err := wait(t, done); err == nil {
				t.Error("no error")
			}
			if err := f.obs.End(); err == nil {
				t.Error("the file could still be ended")
			}
			if _, err := record.ReadObservation(f.obsPath); err == nil {
				t.Error("a file with a hole was accepted")
			}
		})
	}
}

func TestAWatchThatNeverOpensIsAnErrorLine(t *testing.T) {
	cases := map[string]http.HandlerFunc{"refused": answer(410, notFound), "hung up": hangUp}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, handler)
			if _, err := f.Watch(context.Background(), 1, from); err == nil {
				t.Error("no error")
			}
			want := []record.Watch{{Watch: 1, Type: "ERROR"}}
			if got := watched(t, f.lines(t)); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestAWatchFromNoVersionIsNotStarted(t *testing.T) {
	f := newFake(t, stream("", stayOpen))
	if _, err := f.Watch(context.Background(), 1, Listed{}); err == nil {
		t.Error("no error")
	}
}
