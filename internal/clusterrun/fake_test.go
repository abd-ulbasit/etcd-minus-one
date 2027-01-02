package clusterrun

// A fake API server, and a fake crictl and systemctl in a folder of their own on PATH. All three
// write what they are asked into one log, so that a test can see the order.

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

type fakeNode struct {
	t      *testing.T
	dir    string // the replies of crictl and systemctl, and the log
	server *httptest.Server
	pki    [3][]byte // ca, certificate, key

	mu      sync.Mutex
	version int
	pods    map[string]map[string]any // by name, as the API server answers them
	maps    map[string]map[string]any
	urls    []string // every request, with its query
	// fault may answer a request in its own way, and then returns true. what is like "LIST pods",
	// "GET pods/keep", "POST configmaps".
	fault func(what string, w http.ResponseWriter) bool

	boxes []box     // the containers of Pods that were created
	sbs   []sandbox // and their sandboxes
	life  life      // restarts, and what else a whole run needs
	// bodies are those of the creates and patches, as they came.
	bodies []string
	out    string  // the cluster.jsonl of a test that makes its own client
	born   int64   // when the API server was created, if not long ago
	etcdAt []int64 // when etcd.sh was called
	// wroteAt is when the fake kubelet wrote the status of ghost a second time.
	wroteAt int64
	// connections counts those the server accepted.
	connections atomic.Int64
}

func newFake(t *testing.T) *fakeNode { t.Helper(); return newFakeWith(t, true) }

func newFakeWith(t *testing.T, tls bool) *fakeNode {
	t.Helper()
	f := &fakeNode{t: t, dir: t.TempDir(), pods: map[string]map[string]any{}, maps: map[string]map[string]any{}, version: 100}
	f.server = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			f.connections.Add(1)
		}
	}
	if tls {
		f.server.StartTLS()
	} else {
		f.server.Start()
	}
	t.Cleanup(func() { f.server.CloseClientConnections(); f.server.Close() })
	f.pki = certificates(t, f.server)
	// Only a client of the TLS fake runs programs: the others have Execute.
	if tls {
		f.programs()
	}
	f.containers()
	f.sandboxes()
	f.services("active", "active")
	return f
}

// programs puts a crictl and a systemctl of the fake on the PATH. A test that does this cannot run
// beside others, as it sets the environment of the whole package.
func (f *fakeNode) programs() {
	bin := f.t.TempDir()
	for name, script := range map[string]string{"crictl": fakeCrictl, "systemctl": fakeSystemctl} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			f.t.Fatal(err)
		}
	}
	f.t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	f.t.Setenv("FAKE", f.dir)
}

// client is a client of the fake for row 4, with the real clock.
func (f *fakeNode) client(out *record.Writer) *Client {
	f.t.Helper()
	row, err := rows.ClusterByNumber(4)
	if err != nil {
		f.t.Fatal(err)
	}
	var run func(context.Context, io.Writer, io.Writer, string, ...string) error
	if f.server.TLS == nil {
		run = f.execute
	}
	p := newProm(f.t)
	c, err := New(Config{Prometheus: p.server.URL, Rules: []string{ownAlert, "A"}, Say: io.Discard,
		Execute: run, Server: f.server.URL, CA: f.pki[0], Cert: f.pki[1], Key: f.pki[2], Row: row,
		Now: record.NewClock().Now, Out: out, Image: "pause:1"})
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// note adds a line to the log that the three fakes share.
func (f *fakeNode) note(line string) {
	out, err := os.OpenFile(filepath.Join(f.dir, "log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		f.t.Error(err)
		return
	}
	defer out.Close()
	fmt.Fprintln(out, line)
}

func (f *fakeNode) log() []string {
	data, err := os.ReadFile(filepath.Join(f.dir, "log"))
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func (f *fakeNode) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/default/"), "/")
	resource, name := parts[0], ""
	if len(parts) > 1 {
		name = path.Base(r.URL.Path)
	}
	what := r.Method + " " + path.Join(resource, name)
	if r.Method == http.MethodGet && name == "" {
		what = "LIST " + resource
	}
	f.note("api " + what)
	f.mu.Lock()
	f.urls = append(f.urls, r.URL.String())
	fault := f.fault
	f.mu.Unlock()
	if f.live(what, w, r) {
		return
	}
	if fault != nil && fault(what, w) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	store := f.pods
	if resource == "configmaps" {
		store = f.maps
	}
	kind := map[string]string{"pods": "Pod", "configmaps": "ConfigMap"}[resource]
	switch {
	case strings.HasPrefix(what, "LIST"):
		items := []any{}
		for _, key := range sorted(store) {
			items = append(items, store[key])
		}
		reply(w, 200, map[string]any{"kind": kind + "List", "metadata": map[string]any{"resourceVersion": strconv.Itoa(f.version)}, "items": items})
	case r.Method == http.MethodGet && store[name] != nil:
		reply(w, 200, store[name])
	default:
		reply(w, 404, map[string]any{"kind": "Status", "reason": "NotFound", "message": name + " not found"})
	}
}

func sorted(m map[string]map[string]any) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func reply(w http.ResponseWriter, code int, body any) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(body)
}

// object is a ConfigMap or Pod as the API server shows it, with a new version.
func (f *fakeNode) object(kind, name string, annotations map[string]string) map[string]any {
	f.version++
	o := map[string]any{"kind": kind, "metadata": map[string]any{"name": name, "uid": "uid-" + name,
		"resourceVersion": strconv.Itoa(f.version), "annotations": annotations}}
	if kind == "Pod" {
		o["status"] = map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}}
	}
	return o
}

func (f *fakeNode) addPod(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pods[name] = f.object("Pod", name, map[string]string{"em1/w1": ""})
}

func newOut(t *testing.T) (*record.Writer, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "cluster.jsonl")
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	w, err := record.NewWriter(out, record.ClusterFile, record.Run{ID: "r1", Part: record.PartB, Commit: "c", Format: record.Format2})
	if err != nil {
		t.Fatal(err)
	}
	return w, file
}

// rounds ends the file and reads it back: what was written must pass internal/record.
func readRounds(t *testing.T, w *record.Writer, file string) []record.Round {
	t.Helper()
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	c, err := record.ReadCluster(file)
	if err != nil {
		t.Fatal(err)
	}
	var all []record.Round
	for _, line := range c.Lines {
		if r, ok := line.(record.Round); ok {
			all = append(all, r)
		}
	}
	return all
}

func round(t *testing.T, c *Client) {
	t.Helper()
	if _, err := c.round(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// certificates gives the three files a client needs, as PEM.
func certificates(t *testing.T, server *httptest.Server) [3][]byte {
	t.Helper()
	// The server asks for no client certificate, so its own will do as ours.
	if server.TLS == nil {
		server = spare()
	}
	own := server.TLS.Certificates[0]
	key, err := marshalKey(own.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: own.Certificate[0]})
	return [3][]byte{certificate, certificate, key}
}

func marshalKey(key any) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE " + "KEY", Bytes: der}), err
}

// spare has the certificates that New wants also where the fake speaks plain HTTP.
var spare = sync.OnceValue(func() *httptest.Server {
	s := httptest.NewUnstartedServer(nil)
	s.StartTLS()
	s.Close()
	return s
})
