package clusterrun

// StatefulSets and Deployments, the objects of rows 1 and 5: where they are, what is read of them,
// and how they are made and changed. Their numbers go into the table. Their template has a mark of
// its own, which their Pods carry.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// appName is the name of the StatefulSet and of the Deployment, and the label of their Pods.
const appName = "web"

// kindOf is what the API server calls an object of this resource, "" for one that we do not know.
func kindOf(resource string) string {
	switch resource {
	case record.ResourcePods:
		return "Pod"
	case record.ResourceStatefulSets:
		return "StatefulSet"
	case record.ResourceDeployments:
		return "Deployment"
	case record.ResourceConfigMaps:
		return "ConfigMap"
	}
	return "" // an answer of any kind is then refused
}

func isWorkload(resource string) bool {
	return resource == record.ResourceStatefulSets || resource == record.ResourceDeployments
}

// collection is the path of the resource in default.
func collection(resource string) string {
	if isWorkload(resource) {
		return "/apis/apps/v1/namespaces/default/" + resource
	}
	return namespace + resource
}

// object is the object of a row as a list or a get showed it.
func (o apiObject) object(resource string) (record.ClusterObject, error) {
	object, err := o.configMap()
	if err == nil && isWorkload(resource) {
		object.Rollout, err = o.rollout()
	}
	return object, err
}

// rollout reads the numbers. One that Kubernetes leaves out is 0.
func (o apiObject) rollout() (*record.Rollout, error) {
	var spec struct {
		Replicas int64
		Template struct {
			Metadata struct{ Annotations map[string]string }
		}
	}
	var status struct{ ObservedGeneration, Replicas, ReadyReplicas, UpdatedReplicas int64 }
	if err := json.Unmarshal(o.Spec, &spec); err != nil {
		return nil, fmt.Errorf("reading the spec of %s: %w", o.Metadata.Name, err)
	}
	if err := json.Unmarshal(o.Status, &status); err != nil {
		return nil, fmt.Errorf("reading the status of %s: %w", o.Metadata.Name, err)
	}
	return &record.Rollout{Wanted: spec.Replicas, TemplateMark: spec.Template.Metadata.Annotations[templateMark],
		Generation: o.Metadata.Generation, ObservedGeneration: status.ObservedGeneration, Replicas: status.Replicas,
		ReadyReplicas: status.ReadyReplicas, UpdatedReplicas: status.UpdatedReplicas}, nil
}

// createWorkload asks for the StatefulSet or Deployment with one replica. The object and its
// template get the mark of the request.
func (c *Client) createWorkload(ctx context.Context, resource string) (record.Request, error) {
	mark := c.nextMark(resource, appName)
	labels := map[string]any{"app": appName}
	spec := map[string]any{"replicas": 1, "selector": map[string]any{"matchLabels": labels},
		"template": map[string]any{"metadata": map[string]any{"labels": labels,
			"annotations": map[string]any{templateMark: mark}}, "spec": c.podSpec("")}}
	body := map[string]any{"apiVersion": "apps/v1", "kind": kindOf(resource),
		"metadata": map[string]any{"name": appName, "annotations": annotated(mark)}, "spec": spec}
	return c.write(ctx, record.Request{Op: record.OpCreate, Resource: resource, Name: appName, Mark: mark},
		http.MethodPost, collection(resource), body, nil)
}

// setTemplate rolls the object to a new template: a merge patch of the mark of the object and of
// the mark of the template. A Pod of the new template carries the latter.
func (c *Client) setTemplate(ctx context.Context, resource string, started func()) (record.Request, error) {
	mark := c.nextMark(resource, appName)
	patch := map[string]any{"metadata": map[string]any{"annotations": annotated(mark)},
		"spec": map[string]any{"template": map[string]any{"metadata": map[string]any{
			"annotations": map[string]any{templateMark: mark}}}}}
	return c.write(ctx, record.Request{Op: record.OpUpdate, Resource: resource, Name: appName, Mark: mark},
		http.MethodPatch, collection(resource)+"/"+appName, patch, started)
}

// setReplicas asks, as another client, for that many Pods: a merge patch of the mark of the object
// and of the replicas. It leaves the template alone.
func (c *Client) setReplicas(ctx context.Context, resource string, replicas int) (record.Request, error) {
	mark := c.nextMark(resource, appName)
	patch := map[string]any{"metadata": map[string]any{"annotations": annotated(mark)},
		"spec": map[string]any{"replicas": replicas}}
	return c.write(ctx, record.Request{Who: other, Op: record.OpUpdate, Resource: resource, Name: appName, Mark: mark},
		http.MethodPatch, collection(resource)+"/"+appName, patch, nil)
}
