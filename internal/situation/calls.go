package situation

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// object says which object is meant: the same name in two resources is two objects.
type object struct{ resource, name string }

func (o object) String() string { return o.resource + " " + o.name }

var resources = []string{record.ResourcePods, record.ResourceConfigMaps, record.ResourceStatefulSets,
	record.ResourceDeployments}

// objectOf is the object that a key of etcd stores, if it is one that we compare.
func objectOf(key string) (object, bool) {
	parts := strings.Split(key, "/")
	if len(parts) != 5 || parts[0] != "" || parts[1] != "registry" || parts[3] != "default" ||
		!slices.Contains(resources, parts[2]) || parts[4] == "" {
		return object{}, false
	}
	return object{parts[2], parts[4]}, true
}

// call is the request line and the answer line of one stream about one of our objects.
type call struct {
	stream int
	object object
	op     string
	did    string // what the flag did to the request
	// start is when minus got the request, sent when it let it go, end when it got the answer. Not when
	// the answer left: minus takes that time after it sent it, and the API server may be done by then.
	start, sent, end int64
	told             record.CallAnswer
	answered         bool

	// For a write: the requests that answer with its revision, or the one it was given to.
	namers []*request
}

// write says that etcd accepted a change. Whether anybody was told is for the audit log.
func (c *call) write() bool {
	return c.answered && c.told.Accepted && (c.op == record.CallPut || c.op == record.CallDelete)
}

func (c *call) revision() string { return fmt.Sprint(c.told.Revision) }

type calls []*call // sorted by start

// half are the lines of one stream.
type half struct {
	requests, answers []record.Message
}

// readCalls joins the two lines of each call. Two parts of minus write them, so the answer can be
// first in the file.
func readCalls(log record.Log) (calls, error) {
	streams := map[int]*half{}
	for _, m := range log.Messages() {
		if m.CallIn == nil {
			continue
		}
		h := streams[m.Stream]
		if h == nil {
			h = &half{}
			streams[m.Stream] = h
		}
		if m.Dir == record.DirRequest {
			h.requests = append(h.requests, m)
		} else {
			h.answers = append(h.answers, m)
		}
	}
	var all calls
	for _, stream := range slices.Sorted(maps.Keys(streams)) {
		c, err := join(stream, streams[stream])
		if err != nil {
			return nil, err
		}
		if c != nil {
			all = append(all, c)
		}
	}
	slices.SortStableFunc(all, func(a, b *call) int { return cmp.Compare(a.start, b.start) })
	return all, nil
}

// join gives nil for a call that is not about one of our objects.
func join(stream int, h *half) (*call, error) {
	if len(h.requests) != 1 {
		return nil, fmt.Errorf("rule: every call of minus has one request line: stream %d has %d",
			stream, len(h.requests))
	}
	m := h.requests[0]
	// What reached etcd is what was sent on. A request that was not sent changed nothing.
	if m.CallOut == nil {
		return nil, nil
	}
	asks := *m.CallOut.CallRequest
	if asks.End != "" && asks.Op != record.CallRange {
		return nil, fmt.Errorf("rule: every write names one object: stream %d, %s of %s to %s at %d",
			stream, asks.Op, asks.Key, asks.End, m.TIn)
	}
	o, ours := objectOf(asks.Key)
	if !ours || asks.End != "" {
		return nil, nil
	}
	c := &call{stream: stream, object: o, op: asks.Op, did: m.Did, start: m.TIn, sent: m.TOut}
	for _, a := range h.answers {
		told := a.CallIn.CallAnswer
		c.answered, c.told.Accepted = true, told.Accepted
		c.told.Revision = max(c.told.Revision, told.Revision)
		c.told.Newest = max(c.told.Newest, told.Newest)
		c.end = max(c.end, a.TIn)
	}
	// Nobody can say whether etcd wrote it.
	if !c.answered && c.op != record.CallRange {
		return nil, fmt.Errorf("rule: every write that reached etcd has its answer line: the %s of %s in stream %d "+
			"at %d has none", c.op, o, stream, c.start)
	}
	return c, nil
}
