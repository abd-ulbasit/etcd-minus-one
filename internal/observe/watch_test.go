package observe

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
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

var from = Listed{Version: "9", Objects: record.Objects{{Name: "keep", Version: "7"}}}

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
	var asked url.Values
	body := event("ADDED", "ghost", "10") + event("MODIFIED", "keep", "11") + event("DELETED", "ghost", "12") +
		event("BOOKMARK", "", "13") + gone
	calls := 0
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		asked = r.URL.Query()
		stream(body, end)(w, r)
	})
	done, err := f.Watch(context.Background(), 2, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"watch": "true", "resourceVersion": "9", "allowWatchBookmarks": "true"} {
		if asked.Get(key) != want {
			t.Errorf("asked %s=%q, want %q", key, asked.Get(key), want)
		}
	}
	want := []record.Watch{
		{Watch: 2, Type: "OPEN", Version: "9", Objects: from.Objects},
		{Watch: 2, Type: "ADDED", Name: "ghost", Version: "10"},
		{Watch: 2, Type: "MODIFIED", Name: "keep", Version: "11"},
		{Watch: 2, Type: "DELETED", Name: "ghost", Version: "12"},
		{Watch: 2, Type: "BOOKMARK", Version: "13"},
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
				time.AfterFunc(100*time.Millisecond, cancel)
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
		"not JSON":             "nonsense\n",
		"not an object":        "[1]\n",
		"unknown type":         event("RENAMED", "keep", "10"),
		"a type of our own":    event("CLOSED", "keep", "10"),
		"added, no version":    event("ADDED", "keep", ""),
		"modified, no name":    event("MODIFIED", "", "10"),
		"bookmark, no version": event("BOOKMARK", "", ""),
		"no type":              `{"object":{}}` + "\n",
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
