package situation

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// checkRan is row 7: count was changed between the two stops, and the Pod made there ran and was
// Ready before the second one, and no outage restarted the API server. In a clean run the same
// without stops.
func (s *story) checkRan(variant fired.Variant) error {
	i := slices.IndexFunc(s.row.Pods, func(p rows.ClusterPod) bool { return p.Name != "keep" })
	if i == -1 {
		return fmt.Errorf("checking row %d: it names no Pod beside keep", s.row.Number)
	}
	ghost := object{record.ResourcePods, s.row.Pods[i].Name}
	created, err := s.theCreate(ghost)
	if err != nil {
		return err
	}
	restart := s.restartOfAPIServer()
	from, until := created.end, restart
	stops := s.outages()
	if variant != fired.Clean {
		from, until = max(from, stops[0].Ready), stops[1].Start
	}
	if !slices.ContainsFunc(s.rounds(), func(r record.Round) bool {
		return r.Start >= from && r.End <= until && ranAndReady(r, ghost.name)
	}) {
		return fmt.Errorf("rule: a round has %s running on the node and Ready in a get, before the second stop: "+
			"none between %d and %d, created at revision %s", ghost, from, until, created.version)
	}
	before, after := created.start, from
	if variant != fired.Clean {
		before, after = stops[0].Start, stops[1].Ready
	}
	if err := s.checkUpdated(variant, stops, created); err != nil {
		return err
	}
	return s.checkSameAPIServer(before, after, restart)
}

// checkUpdated wants the object of the row created before the first stop, and updated as often as
// the row says between the end of that stop and the create of ghost. A copy that is taken after the
// updates has them all: etcd still goes back behind ghost, and the run shows nothing about the object.
func (s *story) checkUpdated(variant fired.Variant, stops []record.Outage, ghost *request) error {
	count := object{s.row.Object.Resource, s.row.Object.Name}
	created, err := s.theCreate(count)
	if err != nil {
		return err
	}
	from := created.end
	if variant != fired.Clean {
		if created.end >= stops[0].Start {
			return fmt.Errorf("rule: %s was there before the first stop: created at %d, the stop at %d",
				count, created.end, stops[0].Start)
		}
		from = stops[0].Ready
	}
	updates := 0
	for _, r := range s.requests {
		if r.object != count || !r.confirmed || r == created {
			continue
		}
		if r.verb == verbDelete || r.start < from || r.end > ghost.start {
			return fmt.Errorf("rule: %s is changed only by updates after the first stop (in a clean run after its "+
				"create) and before the create of %s: %v is not between %d and %d", count, ghost.object, r, from,
				ghost.start)
		}
		updates++
	}
	want := 0
	for _, step := range s.row.Steps {
		if step == rows.Update {
			want++
		}
	}
	if updates != want {
		return fmt.Errorf("rule: %s is updated %d times before the create of %s: the audit log has %d",
			count, want, ghost.object, updates)
	}
	return nil
}

// restartOfAPIServer is when the first restart that we asked for began, which is the first step of
// healing.
func (s *story) restartOfAPIServer() int64 {
	at := int64(math.MaxInt64)
	for _, line := range s.files.Cluster.Lines {
		// Any other line gives the zero Step, which is of no kind.
		if step, _ := line.(record.Step); step.What == record.StepAPIServer {
			at = min(at, step.Start)
		}
	}
	return at
}

func (s *story) rounds() []record.Round {
	var all []record.Round
	for _, line := range s.files.Cluster.Lines {
		if r, ok := line.(record.Round); ok {
			all = append(all, r)
		}
	}
	return all
}

// ranAndReady wants the same Pod, by its UID, running on the node and Ready in the get.
func ranAndReady(r record.Round, name string) bool {
	return slices.ContainsFunc(r.Gets, func(g record.Get) bool {
		if g.Resource != record.ResourcePods || g.Name != name || !g.OK || g.Pod == nil || !g.Pod.Ready {
			return false
		}
		return r.Node.OK && slices.ContainsFunc(r.Node.Items, func(p record.NodePod) bool {
			return p.Name == name && p.UID == g.Pod.UID && slices.ContainsFunc(p.Containers,
				func(c record.Container) bool { return c.State == record.StateRunning })
		})
	})
}

// checkSameAPIServer wants every reading of the programs until our restart to show one attempt of
// the API server, with a reading before the time "before" and one after "after".
func (s *story) checkSameAPIServer(before, after, restart int64) error {
	var first *record.StaticPod
	early, late := false, false
	rounds := s.rounds()
	slices.SortFunc(rounds, func(a, b record.Round) int { return cmp.Compare(a.Start, b.Start) })
	for _, r := range rounds {
		p := r.Programs
		if !p.OK || p.End > restart {
			continue
		}
		early, late = early || p.End <= before, late || p.Start >= after
		if first == nil {
			first = &p.Programs.APIServer
			continue
		}
		if a := p.Programs.APIServer; a.Attempt != first.Attempt || a.Start != first.Start {
			return fmt.Errorf("rule: no outage restarted the API server: attempt %d from %d, and at %d attempt "+
				"%d from %d", first.Attempt, first.Start, p.Start, a.Attempt, a.Start)
		}
	}
	if !early || !late {
		return fmt.Errorf("rule: the API server was read before %d and after %d: before %v, after %v",
			before, after, early, late)
	}
	return nil
}
