package situation

import (
	"fmt"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The two patches of a clean run start at least this far apart. Our client counts from the written
// start of the first.
const apartLeast = 500_000

// patches are the two writes of row 5: the template of one person, the replicas of another.
type patches struct{ template, replicas *request }

// checkPatches is row 5: the held update is one person's patch, the other's was confirmed
// meanwhile, the patches began after GO, and nobody else wrote the Deployment in between.
func (s *story) checkPatches(variant fired.Variant) error {
	web := object{record.ResourceDeployments, "web"}
	ours, starts, err := s.ourPatches(web)
	if err != nil {
		return err
	}
	if err := s.checkQuiet(web, min(ours.template.start, ours.replicas.start)); err != nil {
		return err
	}
	if variant == fired.Clean {
		if starts[1]-starts[0] < apartLeast {
			return fmt.Errorf("rule: the two patches of %s were sent at least half a second apart: the template at %d, "+
				"the replicas at %d", web, starts[0], starts[1])
		}
		return nil
	}
	return s.checkHeld(variant, web, ours)
}

// ourPatches finds the two updates of the object that our client made, in cluster.jsonl and in the
// audit log. The one with the mark of the row wrote the template. starts are when our client sent
// the template and the replicas.
func (s *story) ourPatches(web object) (patches, [2]int64, error) {
	var ours patches
	var starts [2]int64
	mark := ""
	for _, pod := range s.row.Pods {
		if pod.Name == "" {
			mark = pod.Mark
		}
	}
	var template, replicas []record.Request
	for _, line := range s.files.Cluster.Lines {
		q, _ := line.(record.Request) // any other line gives the zero Request, which is not OK
		switch {
		case !q.OK || q.Op != record.OpUpdate || q.Resource != web.resource || q.Name != web.name:
		case q.Mark == mark:
			template = append(template, q)
		default:
			replicas = append(replicas, q)
		}
	}
	if len(template) != 1 || len(replicas) != 1 {
		return ours, starts, fmt.Errorf("rule: two patches of %s were confirmed, one with the mark %s: "+
			"cluster.jsonl has %d with the mark and %d without", web, mark, len(template), len(replicas))
	}
	for i, into := range []**request{&ours.template, &ours.replicas} {
		q := []record.Request{template[0], replicas[0]}[i]
		var same []*request
		// r.start against q.End, not r.end as in checkOurs, on purpose: an answer with our revision
		// that began while we still waited counts too, though it ended later. Two that fit refuse.
		for _, r := range s.requests {
			if r.object == web && r.confirmed && r.version == q.Version && r.start >= q.Start && r.start <= q.End {
				same = append(same, r)
			}
		}
		if len(same) != 1 {
			return ours, starts, fmt.Errorf("rule: each patch of ours is one request in the audit log: %d fit "+
				"our update of %s, revision %s, at %d", len(same), web, q.Version, q.Start)
		}
		*into, starts[i] = same[0], q.Start
	}
	return ours, starts, nil
}

// checkQuiet wants the first patch to have begun after GO was confirmed, and no confirmed write of
// the object from the time GO was asked for until then.
func (s *story) checkQuiet(web object, first int64) error {
	created, err := s.theCreate(marker)
	if err != nil {
		return err
	}
	if first <= created.end {
		return fmt.Errorf("rule: the first patch began after GO was confirmed: that of %s began at %d, GO at %d",
			web, first, created.end)
	}
	for _, r := range s.requests {
		if r.object == web && r.confirmed && r.end > created.start && r.start < first {
			return fmt.Errorf("rule: nobody wrote %s between GO and the first patch: %v, revision %s, is "+
				"there, GO at %d, the patch at %d", web, r, r.version, created.start, first)
		}
	}
	return nil
}

// checkHeld wants the held call to be that of the template patch, and the replicas patched while
// it waited.
func (s *story) checkHeld(variant fired.Variant, web object, ours patches) error {
	var marked []*call
	for _, c := range s.calls {
		if c.object == web && c.did != record.DidNothing {
			marked = append(marked, c)
		}
	}
	if len(marked) != 1 {
		return fmt.Errorf("rule: minus held one call of %s: %d are marked", web, len(marked))
	}
	held := marked[0]
	if err := s.checkWhose(web, held, ours.template); err != nil {
		return err
	}
	// The break is accepted by etcd and is the write of the patch. The twin is refused, and the
	// patch is written afterwards.
	wrote := held.write() && held.revision() == ours.template.version
	if variant == fired.Break && !wrote || variant == fired.Twin && (!held.answered || held.told.Accepted) {
		return fmt.Errorf("rule: etcd accepted the held call in a break and refused it in a twin: %s, revision "+
			"%d, at %d, accepted %v", web, held.told.Revision, held.start, held.told.Accepted)
	}
	if r := ours.replicas; r.start < held.start || r.end > held.sent {
		return fmt.Errorf("rule: the replicas were asked for and confirmed during the hold: %s, revision %s, "+
			"from %d to %d, the hold from %d to %d", web, r.version, r.start, r.end, held.start, held.sent)
	}
	return nil
}

// checkWhose wants the held call inside the template patch, and inside no other write of the object.
func (s *story) checkWhose(web object, held *call, template *request) error {
	if !template.holds(held) {
		return fmt.Errorf("rule: the held call lies inside the request that wrote the template: %s, revision %d, "+
			"from %d to %d, is not in %v", web, held.told.Revision, held.start, held.end, template)
	}
	for _, r := range s.requests {
		if r != template && r.object == web && r.holds(held) {
			return fmt.Errorf("rule: the held call lies inside the request that wrote the template alone: %s, "+
				"revision %d, at %d, is also inside %v", web, held.told.Revision, held.start, r)
		}
	}
	return nil
}
