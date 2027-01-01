package situation

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	verbCreate = "create"
	verbUpdate = "update"
	verbPatch  = "patch"
	verbDelete = "delete"
	verbWatch  = "watch"

	// The API server makes this message up with code 200 when nobody was answered.
	closedEarly = "Connection closed early"
)

// request is one write that the audit log has of one of our objects.
type request struct {
	object     object // name is "" for a create that failed before it had one
	verb, sub  string
	start, end int64
	code       int64
	message    string
	// confirmed says that somebody was told that it succeeded.
	confirmed bool
	version   string // of the answer, "" when it has none
	deletion  bool   // the answer has a deletion time

	calls []*call // its writes
}

func (r *request) String() string {
	return fmt.Sprintf("the %s of %s at %d (code %d %s)", r.verb, r.object, r.start, r.code, r.message)
}

// holds says that the call lies within the request.
func (r *request) holds(c *call) bool { return r.start <= c.start && c.end <= r.end }

// removes says that it can be two writes: the last delete of a Pod is a put and then a delete. With
// another verb, or on another resource, a second write is one that we do not know of.
func (r *request) removes() bool {
	return r.object.resource == record.ResourcePods && r.verb == verbDelete
}

func readRequests(events []record.AuditEvent) ([]*request, error) {
	var all []*request
	for _, e := range events {
		if e.Namespace != "default" || !slices.Contains(resources, e.Resource) {
			continue
		}
		if e.Verb == "deletecollection" {
			return nil, fmt.Errorf("rule: every write names one object: a deletecollection of %s at %d names none",
				e.Resource, e.Start)
		}
		// An eviction is two puts of a kind of its own. No row makes one, so we do not guess at it.
		if e.Verb == verbCreate && e.Subresource == "eviction" {
			return nil, fmt.Errorf("rule: no row makes an eviction: the create of %s %s at %d is one",
				e.Resource, e.Name, e.Start)
		}
		if !slices.Contains([]string{verbCreate, verbUpdate, verbPatch, verbDelete}, e.Verb) ||
			e.Stage == record.StageResponseStarted {
			continue
		}
		r := &request{object: object{e.Resource, e.Name}, verb: e.Verb, sub: e.Subresource,
			start: e.Start, end: e.End, code: e.Code, message: e.Message}
		r.confirmed = e.Stage == record.StageResponseComplete && e.Code >= http.StatusOK &&
			e.Code < http.StatusMultipleChoices && e.Message != closedEarly
		if a := e.Answer; a != nil && r.confirmed {
			r.version, r.deletion = a.Version, a.Deleted != 0
			r.object.name = cmp.Or(r.object.name, a.Name)
		}
		if r.confirmed && r.object.name == "" {
			return nil, fmt.Errorf("rule: every write names one object: %v has no name", r)
		}
		all = append(all, r)
	}
	slices.SortStableFunc(all, func(a, b *request) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end),
			cmp.Compare(a.object.String(), b.object.String()), cmp.Compare(a.verb, b.verb),
			cmp.Compare(a.version, b.version))
	})
	return all, nil
}
