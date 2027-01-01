package clusterrun

// A fake of the controller of a StatefulSet or Deployment. It keeps the object, makes its Pods anew
// when the template changes, and notes every write, as the logs of a real run would.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
)

const appsPath = "/apis/apps/v1/namespaces/default/"

type controller struct {
	f                             *fakeNode
	writes                        []cluster.Write // those of the controller itself
	types                         []string        // the Content-Type of each patch
	resource                      string
	name, mark, template          string
	marks                         map[string]string
	version, generation, replicas int
	busy, unready                 int64 // after the create: status writes go on, the Pod is not Ready
	created                       int64
	began                         func(at int64)
	refused                       string   // a change that is answered with an error, as in TestRow5EndsAtARefusal
	pods                          []string // those of the object, by name
	made                          int      // how many Pods a Deployment has had, for their names
	// other, if set, holds the answer of the first patch until the second one has been served.
	other   chan struct{}
	patches int
	arrived chan struct{} // closed when the first patch is there
}

func control(f *fakeNode) *controller {
	c := &controller{f: f, marks: map[string]string{}, arrived: make(chan struct{})}
	f.life.apps = c
	return c
}

// wrote notes a write of the controller and gives the version it has.
func (c *controller) wrote(resource, name string, version int, gone bool) {
	at := c.f.time()
	c.writes = append(c.writes, cluster.Write{Resource: resource, Name: name, Version: strconv.Itoa(version),
		Asked: at, Confirmed: at, Gone: gone})
}

// pod makes a Pod of the template, in place of one of the same name.
func (c *controller) pod(name string, ready bool) {
	f := c.f
	o := f.object("Pod", name, map[string]string{"em1/template": c.template})
	if !ready {
		o["status"] = map[string]any{"phase": "Running"}
	}
	f.pods[name] = o
	c.wrote("pods", name, f.version, false)
}

// scale makes the Pods that are missing, and lets the node run them.
func (c *controller) scale(ready bool) {
	f := c.f
	for len(c.pods) < c.replicas {
		name := c.name + "-0"
		if c.resource == "deployments" {
			c.made++
			name = c.name + "-" + c.template + "-" + strconv.Itoa(c.made)
		}
		c.pods = append(c.pods, name)
		c.pod(name, ready)
		f.boxes = append(f.boxes, inDefault(name, "s-"+name))
		f.sbs = append(f.sbs, sandbox{"s-" + name, "default", name, "template:" + c.template})
		f.containers(f.boxes...)
		f.sandboxes(f.sbs...)
	}
}

func (c *controller) show() map[string]any {
	kind := map[string]string{"statefulsets": "StatefulSet", "deployments": "Deployment"}[c.resource]
	return map[string]any{"kind": kind, "metadata": map[string]any{"name": c.name, "uid": "uid-" + c.name,
		"resourceVersion": strconv.Itoa(c.version), "generation": c.generation, "annotations": c.marks},
		"spec": map[string]any{"replicas": c.replicas, "template": map[string]any{"metadata": map[string]any{
			"annotations": map[string]string{"em1/template": c.template}}}},
		"status": map[string]any{"observedGeneration": c.generation, "replicas": c.replicas,
			"readyReplicas": c.replicas, "updatedReplicas": c.replicas}}
}

// serve answers what is about StatefulSets and Deployments, with f.mu held.
func (c *controller) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, appsPath), "/")
	c.settle()
	switch {
	case r.Method == http.MethodGet && len(parts) == 1:
		items := []any{}
		if c.name != "" && parts[0] == c.resource {
			items = append(items, c.show())
		}
		reply(w, 200, map[string]any{"kind": map[string]string{"statefulsets": "StatefulSetList", "deployments": "DeploymentList"}[parts[0]], "metadata": map[string]any{}, "items": items})
	case r.Method == http.MethodGet && c.name == parts[len(parts)-1]:
		reply(w, 200, c.show())
	case r.Method == http.MethodGet:
		reply(w, 404, map[string]any{"kind": "Status", "reason": "NotFound", "message": "not found"})
	default:
		c.change(w, r, parts[0])
	}
}

// change is a create or a merge patch.
func (c *controller) change(w http.ResponseWriter, r *http.Request, resource string) {
	f := c.f
	body, _ := io.ReadAll(r.Body)
	// A method, or "replicas" or "template" for the patch that has it.
	if r.Method == c.refused || c.refused != "" && r.Method == http.MethodPatch &&
		strings.Contains(string(body), `"`+c.refused+`"`) {
		reply(w, 409, map[string]any{"kind": "Status", "reason": "Conflict", "message": "the object has been modified"})
		return
	}
	f.bodies = append(f.bodies, string(body))
	var asked struct {
		Metadata struct {
			Name        string
			Annotations map[string]string
		}
		Spec struct {
			Replicas *int
			Template *struct {
				Metadata struct{ Annotations map[string]string }
			}
		}
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		f.t.Error(err)
	}
	for k, v := range asked.Metadata.Annotations {
		c.marks[k] = v
	}
	if asked.Spec.Replicas != nil {
		c.replicas = *asked.Spec.Replicas
	}
	f.version++
	c.version, c.generation = f.version, c.generation+1
	if r.Method == http.MethodPatch {
		c.types = append(c.types, r.Header.Get("Content-Type"))
		c.patches++
		if c.patches == 1 {
			close(c.arrived)
		}
	} else {
		c.resource, c.name = resource, asked.Metadata.Name
	}
	// The answer shows the object as this change left it.
	answer, err := json.Marshal(c.show())
	if err != nil {
		f.t.Error(err)
	}
	switch t := asked.Spec.Template; {
	case t != nil:
		c.rollOut(t.Metadata.Annotations["em1/template"], r.Method == http.MethodPost)
	default:
		c.scale(true)
	}
	if r.Method == http.MethodPatch {
		c.hold()
	}
	w.Write(answer)
}

// hold lets the first patch wait for the second, with f.mu free so that the second is served. It
// gives up after 5 seconds, for a client that sends the second only after the first came back.
func (c *controller) hold() {
	switch {
	case c.other == nil:
	case c.patches == 1:
		c.f.mu.Unlock()
		defer c.f.mu.Lock()
		select {
		case <-c.other:
		case <-time.After(5 * time.Second):
		}
		// The client must have the second answer before the clock moves: its line is in the file.
		c.inFile("w3")
		// The hold of minus, on the clock of the fake.
		c.f.sleep(context.Background(), 2*time.Second)
	default:
		close(c.other)
	}
}

// inFile waits until the line of the request with this mark is in the file, at most 5 seconds.
func (c *controller) inFile(mark string) {
	for range 5000 {
		if data, _ := os.ReadFile(c.f.out); bytes.Contains(data, []byte(`"mark":"`+mark+`"`)) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// rollOut deletes the Pods of the old template and makes those of the new.
func (c *controller) rollOut(template string, first bool) {
	f := c.f
	c.template = template
	for _, name := range c.pods {
		f.version++
		c.wrote("pods", name, f.version, true)
		f.stopRunning(name)
		delete(f.pods, name)
	}
	c.pods = nil
	c.created = f.time()
	c.scale(c.unready == 0 || !first)
	if first && c.began != nil {
		c.began(c.created)
	}
}

// settle does what happens by itself: the Pod becomes Ready, and the status is written for a while.
func (c *controller) settle() {
	f := c.f
	if c.name == "" {
		return
	}
	now := f.time()
	if c.unready > 0 && now >= c.created+c.unready {
		c.unready, c.created = 0, now // and the status is written for a while again
		for _, name := range c.pods {
			c.pod(name, true)
		}
	}
	if now < c.created+c.busy {
		f.version++
		c.version = f.version
		c.wrote(c.resource, c.name, c.version, false)
	}
}

// stopRunning takes the containers and the sandbox of a Pod away.
func (f *fakeNode) stopRunning(pod string) {
	var boxes []box
	for _, b := range f.boxes {
		if b.sandbox != "s-"+pod {
			boxes = append(boxes, b)
		}
	}
	var sbs []sandbox
	for _, s := range f.sbs {
		if s.name != pod {
			sbs = append(sbs, s)
		}
	}
	f.boxes, f.sbs = boxes, sbs
}
