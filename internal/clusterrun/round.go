package clusterrun

import (
	"context"
	"errors"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// expect notes a Pod that a request of ours names. Every later round gets it.
func (c *Client) expect(name string) {
	if !slices.Contains(c.expected, name) {
		c.expected = append(c.expected, name)
	}
}

// round asks everything once and writes one line. A request or reading that fails is part of the
// line. The error is only that the line could not be written.
func (c *Client) round(ctx context.Context) (record.Round, error) {
	r := record.Round{Start: c.config.Now()}
	r.Before = c.lists(ctx)
	r.Gets = c.gets(ctx, r.Before.Pods.Items)
	// The node is read between the two lists, so that a Pod about which they differ may be either.
	var containers []container
	var readErr error
	r.Node.Asked = c.timed(func() error {
		r.Node.Items, containers, readErr = c.readNode(ctx)
		return readErr
	})
	r.After = c.lists(ctx)
	r.Programs.Asked = c.timed(func() error {
		if containers == nil {
			return errors.Join(errors.New("crictl listed no containers"), readErr)
		}
		var err error
		r.Programs.Programs, err = c.readPrograms(ctx, containers)
		return err
	})
	// The programs of the containers are those of the last reading of crictl that could be read.
	if containers != nil {
		r.Programs.Start = r.Node.Start
	}
	r.End = c.config.Now()
	c.onNode = nil
	for _, p := range r.Node.Items {
		c.onNode = append(c.onNode, p.Name)
	}
	return r, c.config.Out.Add(r)
}

func (c *Client) lists(ctx context.Context) record.Lists {
	pods := c.listPods(ctx)
	return record.Lists{Pods: pods, Objects: c.listObjects(ctx)}
}

// gets asks for the object of the row, and for each Pod that the list, the node in the round
// before, or a request of ours names.
func (c *Client) gets(ctx context.Context, listed record.Pods) record.Gets {
	object := c.config.Row.Object
	all := record.Gets{c.get(ctx, object.Resource, object.Name)}
	var names []string
	for _, p := range listed {
		names = append(names, p.Name)
	}
	names = slices.Concat(names, c.onNode, c.expected)
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		all = append(all, c.get(ctx, record.ResourcePods, name))
	}
	return all
}
