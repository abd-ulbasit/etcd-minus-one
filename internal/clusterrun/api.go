package clusterrun

// The gets and lists, and what we keep of their answers. A list never sets a resourceVersion:
// with 0 it is answered from the cache at once, and without one the API server asks etcd how far
// its watch is. That answer is the later message that the twins of rows 1 and 4 need.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const namespace = "/api/v1/namespaces/default/"

// templateMark is the annotation a template gets, and so each of its Pods. A mark of a request
// of ours is the annotation em1/w1, em1/w2 and so on.
const templateMark = "em1/template"

var markAnnotation = regexp.MustCompile(`^em1/(w[1-9][0-9]*)$`)

// marksOf gives the marks among these annotations, sorted. [] means none.
func marksOf(annotations map[string]string) []string {
	marks := []string{}
	for _, name := range slices.Sorted(maps.Keys(annotations)) {
		if m := markAnnotation.FindStringSubmatch(name); m != nil {
			marks = append(marks, m[1])
		}
	}
	return marks
}

// apiObject is what we read of a Pod, of the object of a row or of a list of them. No other content is
// kept.
type apiObject struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name, UID, ResourceVersion, Continue string
		Generation                           int64
		DeletionTimestamp                    *string
		Annotations                          map[string]string
	} `json:"metadata"`
	Spec   json.RawMessage `json:"spec"`
	Status json.RawMessage `json:"status"`
	Items  *[]apiObject    `json:"items"`
}

func (o apiObject) complete() error {
	if m := o.Metadata; m.Name == "" || m.UID == "" || m.ResourceVersion == "" {
		return errors.New("an object in the answer has no name, UID or version")
	}
	return nil
}

func (o apiObject) pod() (record.Pod, error) {
	if err := o.complete(); err != nil {
		return record.Pod{}, err
	}
	var status struct {
		Phase      string
		Conditions []struct{ Type, Status string }
	}
	if err := json.Unmarshal(o.Status, &status); err != nil {
		return record.Pod{}, fmt.Errorf("reading the status of a Pod: %w", err)
	}
	switch status.Phase {
	case record.PhasePending, record.PhaseRunning, record.PhaseSucceeded, record.PhaseFailed, record.PhaseUnknown:
	default:
		return record.Pod{}, fmt.Errorf("a Pod has the phase %q", status.Phase)
	}
	p := record.Pod{Name: o.Metadata.Name, UID: o.Metadata.UID, Version: o.Metadata.ResourceVersion,
		Marks: marksOf(o.Metadata.Annotations), TemplateMark: o.Metadata.Annotations[templateMark],
		Phase: status.Phase, Deleting: o.Metadata.DeletionTimestamp != nil}
	for _, condition := range status.Conditions {
		p.Ready = p.Ready || condition.Type == "Ready" && condition.Status == "True"
	}
	return p, nil
}

func (o apiObject) configMap() (record.ClusterObject, error) {
	return record.ClusterObject{Name: o.Metadata.Name, UID: o.Metadata.UID, Version: o.Metadata.ResourceVersion,
		Marks: marksOf(o.Metadata.Annotations)}, o.complete()
}

// readAnswer reads an answer and wants it to be of this kind.
func readAnswer(body []byte, kind string) (apiObject, error) {
	var o apiObject
	if err := json.Unmarshal(body, &o); err != nil {
		return o, fmt.Errorf("reading the answer: %w", err)
	}
	if o.Kind != kind {
		return o, fmt.Errorf("the answer is a %q, not a %s", o.Kind, kind)
	}
	return o, nil
}

// readList reads a whole list. Half a list would read as objects that are gone.
func readList(body []byte, kind string) ([]apiObject, error) {
	list, err := readAnswer(body, kind+"List")
	if err != nil {
		return nil, err
	}
	if list.Items == nil || list.Metadata.Continue != "" {
		return nil, errors.New("the answer has no items, or is not the whole list")
	}
	names := map[string]bool{}
	for _, item := range *list.Items {
		if names[item.Metadata.Name] {
			return nil, fmt.Errorf("the list has %q twice", item.Metadata.Name)
		}
		names[item.Metadata.Name] = true
	}
	return *list.Items, nil
}

func readPods(body []byte) (record.Pods, error) {
	items, err := readList(body, "Pod")
	if err != nil {
		return nil, err
	}
	pods := record.Pods{}
	for _, item := range items {
		p, err := item.pod()
		if err != nil {
			return nil, err
		}
		pods = append(pods, p)
	}
	return pods, nil
}

// readObjects keeps the object of the row alone: of a ConfigMap we did not create, nothing.
func readObjects(body []byte, resource, name string) (record.ClusterObjects, error) {
	items, err := readList(body, kindOf(resource))
	if err != nil {
		return nil, err
	}
	objects := record.ClusterObjects{}
	for _, item := range items {
		if item.Metadata.Name != name {
			continue
		}
		o, err := item.object(resource)
		if err != nil {
			return nil, err
		}
		objects = append(objects, o)
	}
	return objects, nil
}

func (c *Client) listPods(ctx context.Context) record.PodList {
	var list record.PodList
	list.Asked = c.timed(func() error {
		body, err := c.ask(ctx, http.MethodGet, namespace+record.ResourcePods, nil)
		if err == nil {
			list.Items, err = readPods(body)
		}
		return err
	})
	return list
}

func (c *Client) listObjects(ctx context.Context) record.ObjectList {
	list := record.ObjectList{Resource: c.config.Row.Object.Resource}
	list.Asked = c.timed(func() error {
		body, err := c.ask(ctx, http.MethodGet, collection(list.Resource), nil)
		if err == nil {
			list.Items, err = readObjects(body, list.Resource, c.config.Row.Object.Name)
		}
		return err
	})
	return list
}

// get reads one Pod, or the object of the row. That it is not there is an answer.
func (c *Client) get(ctx context.Context, resource, name string) record.Get {
	g := record.Get{Resource: resource, Name: name}
	g.Asked = c.timed(func() error {
		body, err := c.ask(ctx, http.MethodGet, collection(resource)+"/"+name, nil)
		if errors.Is(err, errNotFound) {
			g.Found = new(bool)
			return nil
		}
		if err == nil {
			err = readGot(&g, body)
		}
		return err
	})
	return g
}

// readGot fills a get from the object that answered it, and sets nothing when it cannot.
func readGot(g *record.Get, body []byte) error {
	o, err := readAnswer(body, kindOf(g.Resource))
	if err != nil {
		return err
	}
	if o.Metadata.Name != g.Name {
		return fmt.Errorf("the answer is about %q, not %s", o.Metadata.Name, g.Name)
	}
	found := true
	if g.Resource == record.ResourcePods {
		pod, err := o.pod()
		if err == nil {
			g.Found, g.Pod = &found, &pod
		}
		return err
	}
	object, err := o.object(g.Resource)
	if err == nil {
		g.Found, g.Object = &found, &object
	}
	return err
}
