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
	"strings"
	"sync"
	"testing"
	"time"
)

// cluster is a fake API server that keeps ConfigMaps, so that a whole run B can be played against it.
// It is "restarted" by the restart command of a test, which makes the files named below. Its watches
// send no events: what a run does with them is tested in watch_test.go.
type cluster struct {
	*fake
	dir string // holds "down", made when the restart begins, and "up", made when it is over

	mu       sync.Mutex
	version  int
	objects  map[string]int
	data     map[string]map[string]string
	requests []string // "METHOD name", "LIST", "WATCH" or "METRICS", in the order they came

	// fault may answer a request in its own way. It gets the request's name and how many of that
	// name came before. It returns true when it has answered.
	fault func(what string, before int, w http.ResponseWriter, r *http.Request) bool
}

func newCluster(t *testing.T) *cluster {
	c := &cluster{dir: t.TempDir(), objects: map[string]int{}, data: map[string]map[string]string{}}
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
	fault := c.fault
	c.mu.Unlock()
	if fault != nil && fault(what, before, w, r) {
		return
	}
	switch {
	case what == "WATCH":
		c.watch(w, r, before)
	case what == "METRICS":
		fmt.Fprintf(w, "apiserver_request_total %d\n", len(c.seen()))
	default:
		c.object(w, r, name)
	}
}

// watch holds the two watches from before the restart open until then, and every later one until
// the client gives up.
func (c *cluster) watch(w http.ResponseWriter, r *http.Request, before int) {
	w.(http.Flusher).Flush()
	for r.Context().Err() == nil && !(before < 2 && c.exists("down")) {
		time.Sleep(time.Millisecond)
	}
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
	item := func(name string) string {
		data, _ := json.Marshal(c.data[name])
		return fmt.Sprintf(`{"kind":"ConfigMap","metadata":{"name":%q,"resourceVersion":"%d"},"data":%s}`,
			name, c.objects[name], data)
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		c.store(r, name)
		c.version++
		c.objects[name] = c.version
		io.WriteString(w, item(name))
	case http.MethodDelete:
		c.version++
		delete(c.objects, name)
		io.WriteString(w, `{"kind":"Status","status":"Success"}`)
	default:
		if name == "configmaps" {
			var items []string
			for _, name := range slices.Sorted(maps.Keys(c.objects)) {
				items = append(items, item(name))
			}
			fmt.Fprintf(w, `{"kind":"ConfigMapList","metadata":{"resourceVersion":"%d"},"items":[%s]}`,
				c.version, strings.Join(items, ","))
			return
		}
		if _, ok := c.objects[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"kind":"Status","code":404,"reason":"NotFound"}`)
			return
		}
		io.WriteString(w, item(name))
	}
}

func (c *cluster) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.requests)
}
