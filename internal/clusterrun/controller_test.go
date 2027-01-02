package clusterrun

// A fake of the controller of a StatefulSet. It keeps the object, makes its Pod anew when the
// template changes, and notes every write, as the logs of a real run would.

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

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
	refused                       string // the method of a change that is answered with an error
}

func control(f *fakeNode) *controller {
	c := &controller{f: f, marks: map[string]string{}}
	f.life.apps = c
	return c
}

// wrote notes a write of the controller and gives the version it has.
func (c *controller) wrote(resource, name string, version int, gone bool) {
	at := c.f.time()
	c.writes = append(c.writes, cluster.Write{Resource: resource, Name: name, Version: strconv.Itoa(version),
		Asked: at, Confirmed: at, Gone: gone})
}

// pod makes the Pod of the template, in place of one that was there.
func (c *controller) pod(ready bool) {
	f, name := c.f, c.name+"-0"
	o := f.object("Pod", name, map[string]string{"em1/template": c.template})
	if !ready {
		o["status"] = map[string]any{"phase": "Running"}
	}
	f.pods[name] = o
	c.wrote("pods", name, f.version, false)
}

func (c *controller) show() map[string]any {
	return map[string]any{"kind": "StatefulSet", "metadata": map[string]any{"name": c.name, "uid": "uid-" + c.name,
		"resourceVersion": strconv.Itoa(c.version), "generation": c.generation, "annotations": c.marks},
		"spec": map[string]any{"replicas": c.replicas, "template": map[string]any{"metadata": map[string]any{
			"annotations": map[string]string{"em1/template": c.template}}}},
		"status": map[string]any{"observedGeneration": c.generation, "replicas": c.replicas,
			"readyReplicas": c.replicas, "updatedReplicas": c.replicas}}
}

// serve answers what is about StatefulSets, with f.mu held.
func (c *controller) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, appsPath), "/")
	c.settle()
	switch {
	case r.Method == http.MethodGet && len(parts) == 1:
		items := []any{}
		if c.name != "" && parts[0] == c.resource {
			items = append(items, c.show())
		}
		reply(w, 200, map[string]any{"kind": "StatefulSetList", "metadata": map[string]any{}, "items": items})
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
	if r.Method == c.refused {
		reply(w, 409, map[string]any{"kind": "Status", "reason": "Conflict", "message": "the object has been modified"})
		return
	}
	body, _ := io.ReadAll(r.Body)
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
	} else {
		c.resource, c.name = resource, asked.Metadata.Name
	}
	reply(w, 200, c.show())
	if t := asked.Spec.Template; t != nil {
		c.rollOut(t.Metadata.Annotations["em1/template"], r.Method == http.MethodPost)
	}
}

// rollOut deletes the Pod of the old template and makes one of the new.
func (c *controller) rollOut(template string, first bool) {
	f, name := c.f, c.name+"-0"
	c.template = template
	if !first {
		f.version++
		c.wrote("pods", name, f.version, true)
		f.stopRunning(name)
	}
	c.created = f.time()
	c.pod(c.unready == 0 || !first)
	f.boxes = append(f.boxes, inDefault(name, "s-"+name))
	f.sbs = append(f.sbs, sandbox{"s-" + name, "default", name, "template:" + template})
	f.containers(f.boxes...)
	f.sandboxes(f.sbs...)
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
		c.pod(true)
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
