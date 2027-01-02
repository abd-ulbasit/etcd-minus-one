package clusterrun

// The part of the fake that lets a whole run be played: Pods that are created run on the node, and
// a stop or restart takes the program away for a while. Its clock moves only when it is read or
// slept on, so a run of many minutes takes seconds.

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

const epoch = 1798797600000000 // 2027-01-01 10:00:00 UTC, in microseconds

type life struct {
	clock     sync.Mutex
	now       int64
	creates   bool          // POST and PATCH change the fake
	away      time.Duration // how long the API server takes to be ready again
	readyAt   int64         // when it is, while it is away
	unhealthy bool          // the kubelet never answers again
	noMetrics bool          // /metrics is refused
	// failMetrics says whether this read of /metrics, counted from 1, is refused.
	failMetrics func(read int) bool
	reads       []int64 // when /metrics was read
	restarted   bool    // the kubelet was restarted
	apps        *controller
	refused     string // the create of this name, or "patch" and a name, is answered with an error
}

func (f *fakeNode) time() int64 {
	f.life.clock.Lock()
	defer f.life.clock.Unlock()
	f.life.now += 10_000
	return f.life.now
}

func (f *fakeNode) sleep(ctx context.Context, d time.Duration) error {
	f.life.clock.Lock()
	defer f.life.clock.Unlock()
	f.life.now += max(0, d.Microseconds())
	return ctx.Err()
}

// live handles what changes the fake. It returns true when it has answered.
func (f *fakeNode) live(what string, w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.exists("stopped") && f.apiServerAway() {
		reply(w, 503, map[string]any{"kind": "Status", "reason": "ServiceUnavailable", "message": "not ready"})
		return true
	}
	switch {
	case strings.HasPrefix(r.URL.Path, appsPath):
		f.life.apps.serve(w, r)
	case r.URL.Path == "/healthz":
		f.healthz(w)
	case r.URL.Path == "/metrics":
		f.life.reads = append(f.life.reads, f.time())
		if f.life.noMetrics || f.life.failMetrics != nil && f.life.failMetrics(len(f.life.reads)) {
			w.WriteHeader(500)
			return true
		}
		io.WriteString(w, "# TYPE a counter\na_total{x=\"1\"} 1\nb_bucket{le=\"1\"} 2\n")
	case f.life.creates && (r.Method == http.MethodPost || r.Method == http.MethodPatch):
		f.change(w, r)
	default:
		return false
	}
	return true
}

// apiServerAway brings the API server back, in a new container, after life.away.
func (f *fakeNode) apiServerAway() bool {
	now := f.time()
	if f.life.readyAt == 0 {
		f.life.readyAt = now + f.life.away.Microseconds()
	}
	if now < f.life.readyAt {
		return true
	}
	if err := os.Remove(filepath.Join(f.dir, "stopped")); err != nil {
		f.t.Error(err)
	}
	again := static("kube-apiserver", f.life.readyAt-1000)
	again.id, again.attempt = "c-kube-apiserver-new", 1
	old := statics()
	old[0].state = "CONTAINER_EXITED"
	f.put("ps.json", psJSON(append(append(old, again), f.boxes...)))
	return false
}

// healthz also gives the kubelet its new start time.
func (f *fakeNode) healthz(w http.ResponseWriter) {
	if f.life.unhealthy {
		w.WriteHeader(500)
		return
	}
	if f.exists("restarting") {
		os.Remove(filepath.Join(f.dir, "restarting"))
		f.life.restarted = true
		started := time.UnixMicro(f.time()).UTC().Format(systemdTime)
		f.put("show.txt", "Id=kubelet.service\nActiveState=active\nExecMainStartTimestamp="+started+"\n\n"+
			"Id=minus.service\nActiveState=active\nExecMainStartTimestamp=Fri 2027-01-01 09:00:00.500000 UTC\n")
	}
	io.WriteString(w, "ok")
}

// change is a create, or a merge patch of a ConfigMap.
func (f *fakeNode) change(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var asked struct {
		Kind     string
		Metadata struct {
			Name        string
			Annotations map[string]string
		}
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		f.t.Error(err)
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/default/"), "/")
	store, kind := f.maps, "ConfigMap"
	if parts[0] == "pods" {
		store, kind = f.pods, "Pod"
	}
	name, annotations := asked.Metadata.Name, asked.Metadata.Annotations
	patched := path.Base(r.URL.Path)
	if r.Method == http.MethodPatch && f.life.refused != "patch "+patched {
		f.patch(w, patched, annotations)
		return
	}
	if name == f.life.refused || r.Method == http.MethodPatch {
		reply(w, 500, map[string]any{"kind": "Status", "message": "etcdserver: request timed out"})
		return
	}
	f.bodies = append(f.bodies, string(body))
	store[name] = f.object(kind, name, annotations)
	if kind == "Pod" {
		f.run(name)
	}
	reply(w, 201, store[name])
}

// patch adds the annotations to a ConfigMap.
func (f *fakeNode) patch(w http.ResponseWriter, name string, annotations map[string]string) {
	meta := f.maps[name]["metadata"].(map[string]any)
	all := maps.Clone(meta["annotations"].(map[string]string))
	maps.Copy(all, annotations)
	f.maps[name] = f.object("ConfigMap", name, all)
	reply(w, 200, f.maps[name])
}

// run lets the node run a Pod that was created.
func (f *fakeNode) run(name string) {
	f.boxes = append(f.boxes, inDefault(name, "s-"+name))
	f.sbs = append(f.sbs, sandbox{"s-" + name, "default", name, "w1"})
	f.containers(f.boxes...)
	f.sandboxes(f.sbs...)
}

// whole is a fake on which a run of row 4 can be played, and its setup.
func whole(t *testing.T) (*fakeNode, Config) {
	t.Helper()
	f := newFakeWith(t, false)
	f.life = life{now: epoch, creates: true, away: 63 * time.Second}
	row, err := rows.ClusterByNumber(4)
	if err != nil {
		t.Fatal(err)
	}
	p := newProm(t)
	p.now = f.time
	return f, Config{Prometheus: p.server.URL, Rules: []string{ownAlert, "A"}, Say: io.Discard,
		Server: f.server.URL, CA: f.pki[0], Cert: f.pki[1], Key: f.pki[2], Row: row, Image: "pause:1",
		Health: f.server.URL + "/healthz", Dir: filepath.Join(t.TempDir(), "out"), Now: f.time, Sleep: f.sleep, Execute: f.execute}
}
