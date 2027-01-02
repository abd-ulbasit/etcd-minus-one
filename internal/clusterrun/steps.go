package clusterrun

// Which steps a row has before the healing.

import (
	"context"
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// steps does what the row does, and gives the last request of it. In rows 1, 4 and 5 the break, the
// twin and the clean run take the same steps, and differ in what minus does. Row 7 has no flag: it
// is the client that stops etcd, and it takes the variant from Config.
func (c *Client) steps(ctx context.Context) (record.Request, error) {
	switch c.config.Row.Number {
	case 1:
		return c.row1(ctx)
	case 4:
		return c.row4(ctx)
	case 5:
		return c.row5(ctx)
	case 7:
		return c.row7(ctx)
	}
	return record.Request{}, fmt.Errorf("row %d has no steps", c.config.Row.Number)
}
