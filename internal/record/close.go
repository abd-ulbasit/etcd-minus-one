package record

import (
	"fmt"

	"google.golang.org/grpc/codes"
)

// The values of Ending.Did. Empty means that minus did nothing to the end of the stream.
const DidAnswered = "answered"

// Close says how a stream ended.
type Close struct {
	Stream int    `json:"stream"`
	Status string `json:"status"` // the name of a gRPC code, such as "OK", as it was sent on
	T      int64  `json:"t"`
	// Ending is there in format 2 and only there, so check the format before reading its fields.
	*Ending
}

// Ending is how etcd ended the stream, which may differ from what was sent on.
type Ending struct {
	TIn      int64  `json:"t_in"`
	StatusIn string `json:"status_in"`
	Did      string `json:"did"` // "", "held" or "answered"
	// Compacted says that etcd refused because that history is gone. The status alone does not:
	// etcd uses OutOfRange also for a revision that is not there yet.
	Compacted bool `json:"compacted"`
}

func (Close) kind() string { return "close" }
func (Close) inLog()       {}

func (c *Close) UnmarshalJSON(data []byte) error {
	type plain Close
	ending := []string{"t_in", "status_in", "did", "compacted"}
	found, err := strict(data, (*plain)(c), []string{"stream", "status", "t"}, ending...)
	if err != nil {
		return err
	}
	return allOrNone(found, ending, "a close line needs all of t_in, status_in, did and compacted, or none")
}

func (c Close) check(v2 bool) error {
	if err := inFormat2(v2, "t_in, status_in, did and compacted", c.Ending != nil); err != nil {
		return err
	}
	if c.Ending != nil {
		if err := c.Ending.check(); err != nil {
			return err
		}
	}
	return first(atLeast1("stream", int64(c.Stream)), grpcCode(c.Status), timeSet("t", c.T))
}

func (e Ending) check() error {
	if err := first(timeSet("t_in", e.TIn), grpcCode(e.StatusIn),
		oneOf("did", e.Did, DidNothing, DidHeld, DidAnswered)); err != nil {
		return err
	}
	if e.Compacted && e.StatusIn != codes.OutOfRange.String() {
		return fmt.Errorf("compacted goes with status_in OutOfRange, not %q", e.StatusIn)
	}
	return nil
}

func grpcCode(name string) error {
	for code := codes.OK; code <= codes.Unauthenticated; code++ {
		if code.String() == name {
			return nil
		}
	}
	return fmt.Errorf("status %q is not the name of a gRPC code", name)
}
