package clusterrun

// The steps of row 1: a StatefulSet is rolled from mark 1 to mark 2. minus hides the update by
// which the delete of its old Pod marks that Pod.

import (
	"context"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	// marker is the ConfigMap that minus waits for: from its create on, the flag acts.
	marker = "go"
	// webPod is the Pod of the StatefulSet.
	webPod = appName + "-0"
)

// row1 gives the last request of the row.
func (c *Client) row1(ctx context.Context) (record.Request, error) {
	var none record.Request
	if _, err := c.create(ctx, record.ResourcePods, keep, ""); err != nil {
		return none, err
	}
	if _, err := c.createWorkload(ctx, record.ResourceStatefulSets); err != nil {
		return none, err
	}
	if err := c.waitQuiet(ctx, keep, webPod); err != nil {
		return none, err
	}
	// No round between GO and the patch: nothing is to happen between them.
	if _, err := c.create(ctx, record.ResourceConfigMaps, marker, ""); err != nil {
		return none, err
	}
	return c.setTemplate(ctx, record.ResourceStatefulSets, nil)
}
