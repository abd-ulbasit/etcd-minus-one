package situation

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// checkDelete is row 1: the API server answered the delete of web-0 with the picked revision, and
// that answer shows the deletion mark. It is read in the audit log: other programs write the same
// Pod, so a client that asks every few seconds can miss that version.
func (s *story) checkDelete(revision int64) error {
	web0 := object{record.ResourcePods, "web-0"}
	created, err := s.theCreate(marker)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(s.calls, func(c *call) bool {
		return c.write() && c.object == web0 && c.op == record.CallPut && c.told.Revision == revision
	})
	if i == -1 {
		return fmt.Errorf("rule: the picked revision marks web-0 for deletion: %s has no put at revision %d",
			web0, revision)
	}
	c := s.calls[i]
	// missing is the first thing that the delete which came furthest lacks.
	missing := "a delete of web-0 was answered with the picked revision"
	for _, r := range c.namers {
		switch {
		case r.verb != verbDelete || r.version != c.revision():
		case r.start <= created.end:
			missing = "that delete began after GO was created"
		case r.code != http.StatusOK:
			missing = "that delete was answered with code 200"
		case !r.deletion:
			missing = "the answer of that delete has a deletion time"
		default:
			return s.checkOnlyDeletes(c)
		}
	}
	return fmt.Errorf("rule: %s: not so for %s, revision %d, written at %d, GO at %d",
		missing, web0, revision, c.start, created.end)
}

// checkOnlyDeletes wants no other kind of request to be answered with the revision while it was
// written: then we could not say that the delete wrote it. Also one that read the key is refused,
// because the read that we see may be that of another request.
func (s *story) checkOnlyDeletes(c *call) error {
	for _, r := range c.namers {
		if r.verb != verbDelete {
			return fmt.Errorf("rule: the picked revision is the write of a delete: %s, revision %d, is the "+
				"answer of %v too", c.object, c.told.Revision, r)
		}
	}
	return nil
}
