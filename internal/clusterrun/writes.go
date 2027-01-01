package clusterrun

// The changes we ask for. Each adds its own mark to the object, so that an answer shows which of
// them it includes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// us is who asks, as the file says it. Row 5 has a second client.
const us = "client"

// nextMark counts the requests about one object: w1 is its create. Row 5 has two clients.
func (c *Client) nextMark(resource, name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.marks[resource+"/"+name]++
	return "w" + strconv.Itoa(c.marks[resource+"/"+name])
}

func annotated(mark string) map[string]any { return map[string]any{"em1/" + mark: ""} }

// create asks for a ConfigMap, or for a Pod that mounts the ConfigMap in mounts, if one is given.
func (c *Client) create(ctx context.Context, resource, name, mounts string) (record.Request, error) {
	mark := c.nextMark(resource, name)
	body := map[string]any{"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": name, "annotations": annotated(mark)}}
	if resource == record.ResourcePods {
		body["kind"], body["spec"] = "Pod", c.podSpec(mounts)
		c.expect(name)
	}
	q, err := c.write(ctx, record.Request{Op: record.OpCreate, Resource: resource, Name: name, Mark: mark},
		http.MethodPost, namespace+resource, body, nil)
	// Every row makes keep first: from there the alerts are read.
	if err == nil && resource == record.ResourcePods && name == keep {
		err = c.startAlerts(ctx)
	}
	return q, err
}

// update adds the mark of the request to an object, with a merge patch: the marks before it stay.
func (c *Client) update(ctx context.Context, resource, name string) (record.Request, error) {
	mark := c.nextMark(resource, name)
	patch := map[string]any{"metadata": map[string]any{"annotations": annotated(mark)}}
	return c.write(ctx, record.Request{Op: record.OpUpdate, Resource: resource, Name: name, Mark: mark},
		http.MethodPatch, namespace+resource+"/"+name, patch, nil)
}

// podSpec is a Pod of the node's pause image. It asks for no token of a service account.
func (c *Client) podSpec(mounts string) map[string]any {
	pause := map[string]any{"name": "pause", "image": c.config.Image, "imagePullPolicy": "Never"}
	spec := map[string]any{"containers": []any{pause}, "automountServiceAccountToken": false}
	if mounts != "" {
		pause["volumeMounts"] = []any{map[string]any{"name": mounts, "mountPath": "/" + mounts}}
		spec["volumes"] = []any{map[string]any{"name": mounts, "configMap": map[string]any{"name": mounts}}}
	}
	return spec
}

// write sends one change and records it. It is ours if q does not say whose it is. A failed one
// ends the run: the rows build on each other. started, if given, is called once the start is read
// and before the request is sent.
func (c *Client) write(ctx context.Context, q record.Request, method, path string, body any,
	started func()) (record.Request, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return q, fmt.Errorf("writing the body of a request: %w", err)
	}
	asked := c.timed(func() error {
		if started != nil {
			started()
		}
		var answer []byte
		if answer, err = c.ask(ctx, method, path, data); err == nil {
			q.Version, err = writtenVersion(q, answer)
		}
		return err
	})
	if q.Who == "" {
		q.Who = us
	}
	q.Start, q.End, q.OK, q.Error = asked.Start, asked.End, asked.OK, asked.Error
	if err != nil {
		err = fmt.Errorf("%s %s %s: %w", q.Op, q.Resource, q.Name, err)
	}
	return q, errors.Join(err, c.config.Out.Add(q))
}

// writtenVersion checks that a success is one: the answer is the object, with our mark.
func writtenVersion(q record.Request, body []byte) (string, error) {
	o, err := readAnswer(body, kindOf(q.Resource))
	switch {
	case err != nil:
		return "", err
	case o.Metadata.Name != q.Name || o.Metadata.ResourceVersion == "":
		return "", fmt.Errorf("the answer is about %q at version %q", o.Metadata.Name, o.Metadata.ResourceVersion)
	case !slices.Contains(marksOf(o.Metadata.Annotations), q.Mark):
		return "", fmt.Errorf("the answer does not have the mark %s", q.Mark)
	}
	return o.Metadata.ResourceVersion, nil
}
