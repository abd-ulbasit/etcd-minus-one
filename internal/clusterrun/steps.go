package clusterrun

// Which steps a row has before the healing.

import (
	"context"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// built says whether the steps of the row are written.
func built(row int) bool { return row == 1 || row == 4 || row == 5 }

// steps does what the row does, and gives the last request of it. The break, the twin and the
// clean run take the same steps: they differ in what minus does.
func (c *Client) steps(ctx context.Context) (record.Request, error) {
	switch c.config.Row.Number {
	case 1:
		return c.row1(ctx)
	case 4:
		return c.row4(ctx)
	case 5:
		return c.row5(ctx)
	}
	return record.Request{}, fmt.Errorf("row %d has no steps", c.config.Row.Number)
}
