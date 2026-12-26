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

// unreadable is an answer of success that the client cannot take. The request did not fail: it is
// what the server showed, so an outage does not ask again for a better one.
type unreadable struct{ error }

// Listed is what a list showed. A watch starts from it.
type Listed struct {
	Version string
	Objects record.Objects
}

// Create makes a ConfigMap with its first mark.
func (c *Client) Create(ctx context.Context, name string) error {
	mark := c.nextMark(name)
	_, err := c.write(ctx, record.Write{Op: record.OpCreate, Name: name, Mark: mark},
		http.MethodPost, configMaps, createBody(name, mark))
	return err
}

// Update adds the next mark to a ConfigMap, whatever its version is now.
func (c *Client) Update(ctx context.Context, name string) error {
	_, err := c.patch(ctx, name, c.nextMark(name))
	return err
}

// patch is Update with a mark that was given before, and returns the new version.
func (c *Client) patch(ctx context.Context, name, mark string) (string, error) {
	return c.write(ctx, record.Write{Op: record.OpUpdate, Name: name, Mark: mark},
		http.MethodPatch, configMaps+"/"+name, updateBody(mark))
}

// Delete removes a ConfigMap.
func (c *Client) Delete(ctx context.Context, name string) error {
	_, err := c.write(ctx, record.Write{Op: record.OpDelete, Name: name}, http.MethodDelete, configMaps+"/"+name, nil)
	return err
}

// write sends one write and records it. line says what is asked for; write fills in the rest, and
// returns the new version.
func (c *Client) write(ctx context.Context, line record.Write, method, path string, body []byte) (string, error) {
	r, err := c.ask(ctx, method, path, body)
	if err == nil {
		line.Version, err = writtenVersion(line, r.body)
	}
	line.Start, line.End, line.OK, line.Error = r.start, r.end, err == nil, errorText(err)
	return line.Version, errors.Join(wrap(line.Op+" "+line.Name, err), c.config.Observations.Add(line))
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
	line, err := c.askGet(ctx, round, name)
	return errors.Join(wrap("get "+name, err), c.config.Observations.Add(line))
}

// askGet is Get without writing the line: a try during an outage may not go into the file.
func (c *Client) askGet(ctx context.Context, round int, name string) (record.Answer, error) {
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
		if err != nil {
			err = unreadable{err}
		}
	}
	line := record.Answer{Start: r.start, End: r.end, Round: round, How: record.HowGet, Name: name,
		OK: err == nil, Objects: objects, Error: errorText(err)}
	return line, err
}

// List reads all ConfigMaps of the namespace, also those that are not ours.
func (c *Client) List(ctx context.Context, round int) (Listed, error) {
	line, listed, err := c.askList(ctx, round)
	return listed, errors.Join(wrap("list", err), c.config.Observations.Add(line))
}

// askList is List without writing the line, as askGet.
func (c *Client) askList(ctx context.Context, round int) (record.Answer, Listed, error) {
	r, err := c.ask(ctx, http.MethodGet, configMaps, nil)
	var listed Listed
	if err == nil {
		if listed, err = readList(r.body); err != nil {
			err = unreadable{err}
		}
	}
	line := record.Answer{Start: r.start, End: r.end, Round: round, How: record.HowList,
		OK: err == nil, Objects: listed.Objects, Error: errorText(err)}
	return line, listed, err
}

// Round reads both objects and the list, under one round number, and page two once page one was
// read.
func (c *Client) Round(ctx context.Context, round int) error {
	keep := c.Get(ctx, round, Keep)
	ghost := c.Get(ctx, round, Ghost)
	_, list := c.List(ctx, round)
	var page error
	if c.token != "" {
		page = c.pageTwo(ctx, round)
	}
	return errors.Join(keep, ghost, list, page)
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
	objects, err := readItems(list.Items)
	if err != nil {
		return Listed{}, err
	}
	return Listed{Version: list.Metadata.ResourceVersion, Objects: objects}, nil
}

func readItems(items []object) (record.Objects, error) {
	objects := record.Objects{}
	for _, item := range items {
		var err error
		if objects, err = appendObject(objects, item); err != nil {
			return nil, err
		}
	}
	return objects, nil
}

func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", doing, err)
}
