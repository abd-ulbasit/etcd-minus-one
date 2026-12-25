package observe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// cluster is a fake API server that keeps ConfigMaps, so that a whole run B can be played against it.
// It is "restarted" by the restart command of a test, and its "etcd" is stopped by a fake lab/etcd.sh:
// both make the files named below. Its watches send events only when tells is set.
type cluster struct {
	*fake
	dir string // "down" when the restart begins, "up" when it is over, "stopped" when etcd was stopped
	// "running" while the fake lab/etcd.sh runs, "scraped" once /metrics was read in that time

	mu       sync.Mutex
	version  int
	objects  map[string]int
	data     map[string]map[string]string
	requests []string // "METHOD name", "LIST", "PAGE", "PAGE2", "WATCH" or "METRICS", in order

	tells   bool         // watches send an event for every write
	events  []storeEvent // every write, for the watches
	slow    string       // the event of keep with this mark is sent late
	stops   int          // how often etcd was stopped
	scraped []int64      // when /metrics was read while the fake lab/etcd.sh ran
	trouble []bool       // which of the requests after a stop are answered 500
	left    []bool       // what is left of trouble after the last stop
	dead    bool         // after a stop every request is answered 500
	dropAt  int          // watch 1 ends at this stop, 0 for never
	tokens  []string     // the continue token of every page two
	ones    int          // how often page one was asked
	expire  int          // from this page two on the token has expired, 0 for never
	plays   Schedule     // the schedule of playRow

	// fault may answer a request in its own way. It gets the request's name and how many of that
	// name came before. It returns true when it has answered.
	fault func(what string, before int, w http.ResponseWriter, r *http.Request) bool
}

func newCluster(t *testing.T) *cluster {
	c := &cluster{dir: t.TempDir(), objects: map[string]int{}, data: map[string]map[string]string{}, plays: short}
	c.fake = newFake(t, c.serve)
	return c
}

// restartCommand takes the watches down and brings the server up again.
func (c *cluster) restartCommand() string {
	return fmt.Sprintf("touch '%s' && sleep 0.2 && touch '%s'", filepath.Join(c.dir, "down"), filepath.Join(c.dir, "up"))
}

func (c *cluster) exists(name string) bool {
	_, err := os.Stat(filepath.Join(c.dir, name))
	return err == nil
}

func (c *cluster) serve(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.URL.Path)
	what := r.Method + " " + name
	switch {
	case r.URL.Query().Get("watch") == "true":
		what = "WATCH"
	case r.URL.Path == "/metrics":
		what = "METRICS"
	case r.Method == http.MethodGet && name == "configmaps" && r.URL.Query().Has("continue"):
		what = "PAGE2"
	case r.Method == http.MethodGet && name == "configmaps" && r.URL.Query().Has("limit"):
		what = "PAGE"
	case r.Method == http.MethodGet && name == "configmaps":
		what = "LIST"
	case r.Method == http.MethodPost:
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		name = Keep
		if strings.Contains(string(body), Ghost) {
			name = Ghost
		}
		what = "POST " + name
	}
	c.mu.Lock()
	before := 0
	for _, seen := range c.requests {
		if seen == what {
			before++
		}
	}
	c.requests = append(c.requests, what)
	if what == "METRICS" && c.exists("running") {
		c.scraped = append(c.scraped, c.config.Clock.Now())
		if err := os.WriteFile(filepath.Join(c.dir, "scraped"), nil, 0o600); err != nil {
			panic(err)
		}
	}
	fault, broken := c.fault, what != "METRICS" && what != "WATCH" && c.broken()
	c.mu.Unlock()
	if broken {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if fault != nil && fault(what, before, w, r) {
		return
	}
	switch {
	case what == "WATCH":
		c.watch(w, r, before)
	case what == "METRICS":
		fmt.Fprintf(w, "apiserver_request_total %d\n", len(c.seen()))
	case what == "PAGE" || what == "PAGE2":
		c.page(w, r)
	default:
		c.object(w, r, name)
	}
}

// watch holds the two watches from before the restart open until then, and every later one until
// the client gives up. Watch 1 may end at a stop of etcd.
func (c *cluster) watch(w http.ResponseWriter, r *http.Request, before int) {
	w.(http.Flusher).Flush()
	sent, _ := strconv.Atoi(r.URL.Query().Get("resourceVersion"))
	for r.Context().Err() == nil && !(before < 2 && c.exists("down")) {
		if before == 0 && c.dropped() {
			return
		}
		sent = c.tell(w, sent)
		time.Sleep(time.Millisecond)
	}
}

type storeEvent struct {
	version    int
	line, mark string
}

// tell sends the events after the version, and returns the version of the last one.
func (c *cluster) tell(w http.ResponseWriter, sent int) int {
	c.mu.Lock()
	events, slow, tells := slices.Clone(c.events), c.slow, c.tells
	c.mu.Unlock()
	for _, e := range events {
		if e.version <= sent || !tells {
			continue
		}
		if slow != "" && e.mark == slow {
			time.Sleep(300 * time.Millisecond)
		}
		io.WriteString(w, e.line)
		w.(http.Flusher).Flush()
		sent = e.version
	}
	return sent
}

// broken says whether this request is one of those that fail after a stop of etcd. c.mu is held.
func (c *cluster) broken() bool {
	c.noteStop()
	if c.dead && c.stops > 0 {
		return true
	}
	if len(c.left) == 0 {
		return false
	}
	fails := c.left[0]
	c.left = c.left[1:]
	return fails
}

// noteStop takes the file of the fake lab/etcd.sh as one stop. c.mu is held.
func (c *cluster) noteStop() {
	if os.Remove(filepath.Join(c.dir, "stopped")) == nil {
		c.stops++
		c.left = slices.Clone(c.trouble)
	}
}

func (c *cluster) dropped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.noteStop()
	return c.dropAt > 0 && c.stops >= c.dropAt
}

// etcdCommand stands for lab/etcd.sh: it notes what it was asked to do and "stops etcd". It returns
// only once /metrics was read meanwhile, so a client that stops reading it never gets past a stop.
// The loop also ends when the folder of the test is gone, so that no shell is left behind.
func (c *cluster) etcdCommand(t *testing.T) string {
	t.Helper()
	script := filepath.Join(c.dir, "etcd.sh")
	c.every = 10 * time.Millisecond
	text := fmt.Sprintf(`#!/bin/sh
cd '%s' || exit 1
echo "$*" >>calls
rm -f scraped
touch stopped running
while [ ! -e scraped ] && [ -e etcd.sh ]; do sleep 0.01; done
rm running
`, c.dir)
	if err := os.WriteFile(script, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return "'" + script + "'"
}

// page answers page one with ghost and a new token, and page two with the rest.
func (c *cluster) page(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	names, next := slices.Sorted(maps.Keys(c.objects)), ""
	if token := r.URL.Query().Get("continue"); token != "" {
		c.tokens = append(c.tokens, token)
		if c.expire > 0 && len(c.tokens) >= c.expire {
			w.WriteHeader(http.StatusGone)
			io.WriteString(w, `{"kind":"Status","code":410,"reason":"Expired","message":"too old"}`)
			return
		}
		names = names[1:]
	} else {
		c.ones++
		names, next = names[:1], fmt.Sprintf("token-%d", c.ones)
	}
	fmt.Fprintf(w, `{"kind":"ConfigMapList","metadata":{"resourceVersion":"%d","continue":%q},"items":[%s]}`,
		c.version, next, c.items(names))
}

func (c *cluster) item(name string) string {
	data, _ := json.Marshal(c.data[name])
	return fmt.Sprintf(`{"kind":"ConfigMap","metadata":{"name":%q,"resourceVersion":"%d"},"data":%s}`,
		name, c.objects[name], data)
}

func (c *cluster) items(names []string) string {
	var items []string
	for _, name := range names {
		items = append(items, c.item(name))
	}
	return strings.Join(items, ",")
}

// changed keeps one event for the watches. c.mu is held.
func (c *cluster) changed(kind, name string) {
	mark := ""
	if marks := slices.Sorted(maps.Keys(c.data[name])); len(marks) > 0 {
		mark = marks[len(marks)-1]
	}
	line := fmt.Sprintf(`{"type":%q,"object":%s}`, kind, c.item(name)) + "\n"
	c.events = append(c.events, storeEvent{c.version, line, mark})
}

// store does a create, a replace or a merge patch to the data of one object.
func (c *cluster) store(r *http.Request, name string) {
	var sent struct{ Data map[string]string }
	if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
		panic(err)
	}
	switch kind := r.Header.Get("Content-Type"); {
	case r.Method == http.MethodPatch && kind != "application/merge-patch+json":
		panic("a patch of type " + kind)
	case r.Method != http.MethodPatch:
		c.data[name] = map[string]string{}
	}
	maps.Copy(c.data[name], sent.Data)
}

func (c *cluster) object(w http.ResponseWriter, r *http.Request, name string) {
	method := r.Method
	c.mu.Lock()
	defer c.mu.Unlock()
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		c.store(r, name)
		c.version++
		c.objects[name] = c.version
		c.changed(map[bool]string{true: "ADDED", false: "MODIFIED"}[method == http.MethodPost], name)
		io.WriteString(w, c.item(name))
	case http.MethodDelete:
		c.version++
		c.objects[name] = c.version
		c.changed("DELETED", name)
		delete(c.objects, name)
		io.WriteString(w, `{"kind":"Status","status":"Success"}`)
	default:
		if name == "configmaps" {
			fmt.Fprintf(w, `{"kind":"ConfigMapList","metadata":{"resourceVersion":"%d"},"items":[%s]}`,
				c.version, c.items(slices.Sorted(maps.Keys(c.objects))))
			return
		}
		if _, ok := c.objects[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"kind":"Status","code":404,"reason":"NotFound"}`)
			return
		}
		io.WriteString(w, c.item(name))
	}
}

func (c *cluster) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.requests)
}
