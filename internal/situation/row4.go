package situation

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

const (
	nodeUser = "system:node:"
	// half a second: how long before the release the node has to have asked.
	lead = 500_000
)

// checkAsked is row 4: the node asked for ghost, with its first contents, after its create was
// confirmed, and at least half a second before minus let ghost go. The status of the Pod that
// mounts it is not looked at: the kubelet writes it at about that time, in another thread.
func (s *story) checkAsked(variant fired.Variant, got []fired.Got) error {
	ghost := object{record.ResourceConfigMaps, "ghost"}
	created, err := s.theCreate(ghost)
	if err != nil {
		return err
	}
	asked, err := GhostAsked(s.files.Audit)
	if err != nil {
		return err
	}
	if asked <= created.end {
		return fmt.Errorf("rule: the node asked for %s after its create was confirmed: it asked at %d, the "+
			"create was answered at %d", ghost, asked, created.end)
	}
	if variant == fired.Clean {
		return nil
	}
	released := int64(math.MaxInt64)
	for _, g := range got {
		released = min(released, g.T)
	}
	if len(got) == 0 {
		return fmt.Errorf("rule: minus let %s go: no watch was sent it, the node asked at %d", ghost, asked)
	}
	if asked > released-lead {
		return fmt.Errorf("rule: the node asked for %s at least half a second before minus let it go: it asked "+
			"at %d, revision %d left at %d", ghost, asked, created.calls[0].told.Revision, released)
	}
	return nil
}

// GhostAsked is when a node first asked for ghost of row 4, as the rule of the row reads it. Package
// fits prints how long before the release that was, so that there is one reading of it.
func GhostAsked(events []record.AuditEvent) (int64, error) {
	return firstAsked(events, object{record.ResourceConfigMaps, "ghost"})
}

// firstAsked is the start of the first watch of the object, with its first contents, that a node
// was answered. A watch is in the audit log twice, with the same start.
func firstAsked(events []record.AuditEvent, o object) (int64, error) {
	first, others := int64(math.MaxInt64), []string{}
	for _, e := range events {
		if e.Verb != verbWatch || e.Resource != o.resource || e.Namespace != "default" || e.Name != o.name ||
			e.Code != http.StatusOK || e.Message == closedEarly || !wantsContents(e.URI) {
			continue
		}
		if strings.HasPrefix(e.User, nodeUser) {
			first = min(first, e.Start)
		} else {
			others = append(others, e.User)
		}
	}
	if first == math.MaxInt64 {
		slices.Sort(others)
		return 0, fmt.Errorf("rule: the node asked for %s with its first contents: the audit log has no such "+
			"watch of a node, and these of others: %q", o, slices.Compact(others))
	}
	return first, nil
}

// wantsContents says that the watch was asked with sendInitialEvents=true.
func wantsContents(uri string) bool {
	parsed, err := url.ParseRequestURI(uri)
	return err == nil && parsed.Query().Get("sendInitialEvents") == "true"
}
