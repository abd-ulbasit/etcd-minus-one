package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The two objects of run B.
const (
	Keep  = "keep"
	Ghost = "ghost"
)

// object is what we read of a ConfigMap, a ConfigMapList or the Status of a delete.
type object struct {
	Kind     string `json:"kind"`
	Status   any    `json:"status"`
	Metadata struct {
		Name            string `json:"name"`
		ResourceVersion string `json:"resourceVersion"`
		Continue        string `json:"continue"`
	} `json:"metadata"`
	Items []object          `json:"items"`
	Data  map[string]string `json:"data"`
}

// Listed is what a list showed. A watch starts from it.
type Listed struct {
	Version string
	Objects record.Objects
}

// Create makes a ConfigMap with its first mark.
func (c *Client) Create(ctx context.Context, name string) error {
	mark := c.nextMark(name)
	return c.write(ctx, record.Write{Op: record.OpCreate, Name: name, Mark: mark},
		http.MethodPost, configMaps, createBody(name, mark))
}

// Update adds the next mark to a ConfigMap, whatever its version is now.
func (c *Client) Update(ctx context.Context, name string) error {
	mark := c.nextMark(name)
	return c.write(ctx, record.Write{Op: record.OpUpdate, Name: name, Mark: mark},
		http.MethodPatch, configMaps+"/"+name, updateBody(mark))
}

// Delete removes a ConfigMap.
func (c *Client) Delete(ctx context.Context, name string) error {
	return c.write(ctx, record.Write{Op: record.OpDelete, Name: name}, http.MethodDelete, configMaps+"/"+name, nil)
}

// write sends one write and records it. line says what is asked for; write fills in the rest.
func (c *Client) write(ctx context.Context, line record.Write, method, path string, body []byte) error {
	r, err := c.ask(ctx, method, path, body)
	if err == nil {
		line.Version, err = writtenVersion(line, r.body)
	}
	line.Start, line.End, line.OK, line.Error = r.start, r.end, err == nil, errorText(err)
	return errors.Join(wrap(line.Op+" "+line.Name, err), c.config.Observations.Add(line))
}

// writtenVersion checks that a success is one, and returns the new version. A delete has none.
func writtenVersion(write record.Write, body []byte) (string, error) {
	var o object
	if err := json.Unmarshal(body, &o); err != nil {
		return "", fmt.Errorf("reading the answer: %w", err)
	}
	if write.Op == record.OpDelete {
		// The object itself as the answer means it is still there, for example held by a finalizer.
		if o.Kind != "Status" || o.Status != "Success" {
			return "", fmt.Errorf("the answer is a %q, not a Status of success: the object may still be there", o.Kind)
		}
		return "", nil
	}
	switch {
	case o.Kind != "ConfigMap":
		return "", fmt.Errorf("the answer is a %q, not a ConfigMap", o.Kind)
	// keep and ghost both count their marks from w1: the mark alone does not say which was written.
	case o.Metadata.Name != write.Name:
		return "", fmt.Errorf("the answer is about %q, not %s", o.Metadata.Name, write.Name)
	case o.Metadata.ResourceVersion == "":
		return "", errors.New("the answer has no version")
	}
	marks, err := marksOf(o)
	if err != nil {
		return "", err
	}
	// Without its own mark the answer is not about this write. Marks of earlier writes are not
	// asked for: that one is gone is for the judge to say, from what the reads show.
	if !slices.Contains(marks, write.Mark) {
		return "", fmt.Errorf("the answer does not have the mark %s", write.Mark)
	}
	return o.Metadata.ResourceVersion, nil
}

// Get reads one object. That it is not there is a good answer with no objects.
func (c *Client) Get(ctx context.Context, round int, name string) error {
	r, err := c.ask(ctx, http.MethodGet, configMaps+"/"+name, nil)
	var objects record.Objects
	var refusal *statusError
	if errors.As(err, &refusal) && refusal.Code == http.StatusNotFound && refusal.Reason == "NotFound" {
		err = nil
	} else if err == nil {
		var o object
		if o, err = readObject(r.body, "ConfigMap"); err == nil {
			objects, err = appendObject(objects, o)
		}
	}
	line := record.Answer{Start: r.start, End: r.end, Round: round, How: record.HowGet, Name: name,
		OK: err == nil, Objects: objects, Error: errorText(err)}
	return errors.Join(wrap("get "+name, err), c.config.Observations.Add(line))
}

// List reads all ConfigMaps of the namespace, also those that are not ours.
func (c *Client) List(ctx context.Context, round int) (Listed, error) {
	r, err := c.ask(ctx, http.MethodGet, configMaps, nil)
	var listed Listed
	if err == nil {
		listed, err = readList(r.body)
	}
	line := record.Answer{Start: r.start, End: r.end, Round: round, How: record.HowList,
		OK: err == nil, Objects: listed.Objects, Error: errorText(err)}
	return listed, errors.Join(wrap("list", err), c.config.Observations.Add(line))
}

// Round reads both objects and the list, under one round number.
func (c *Client) Round(ctx context.Context, round int) error {
	keep := c.Get(ctx, round, Keep)
	ghost := c.Get(ctx, round, Ghost)
	_, list := c.List(ctx, round)
	return errors.Join(keep, ghost, list)
}

func readObject(body []byte, kind string) (object, error) {
	var o object
	if err := json.Unmarshal(body, &o); err != nil {
		return o, fmt.Errorf("reading the answer: %w", err)
	}
	if o.Kind != kind {
		return o, fmt.Errorf("the answer is a %q, not a %s", o.Kind, kind)
	}
	return o, nil
}

func readList(body []byte) (Listed, error) {
	list, err := readObject(body, "ConfigMapList")
	if err != nil {
		return Listed{}, err
	}
	if list.Metadata.ResourceVersion == "" || list.Metadata.Continue != "" {
		return Listed{}, errors.New("the list has no version, or is not the whole list")
	}
	objects := record.Objects{}
	for _, item := range list.Items {
		if objects, err = appendObject(objects, item); err != nil {
			return Listed{}, err
		}
	}
	return Listed{Version: list.Metadata.ResourceVersion, Objects: objects}, nil
}

func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", doing, err)
}
