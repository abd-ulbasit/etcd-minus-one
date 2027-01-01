package situation

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/cluster"
	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// marker is the ConfigMap that is created just before the step of a row.
var marker = object{record.ResourceConfigMaps, "go"}

// Check is Writes for a run that also has to show the situation of its row. report is what
// fired.CheckCluster said about the log of minus of this run. A refused run has no list.
func Check(f Files, row rows.ClusterRow, variant fired.Variant, report fired.Report) ([]cluster.Write, error) {
	if !slices.Contains([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, variant) {
		return nil, fmt.Errorf("checking row %d, %q: want break, twin or clean", row.Number, variant)
	}
	s, err := read(f)
	if err != nil {
		return nil, err
	}
	s.row = row
	if err := s.checkStops(variant); err != nil {
		return nil, err
	}
	switch row.Number {
	case 1:
		err = s.checkDelete(report.Revision)
	case 4:
		err = s.checkAsked(variant, report.Got)
	case 5:
		err = s.checkPatches(variant)
	case 7:
		err = s.checkRan(variant)
	default:
		err = fmt.Errorf("checking row %d: there is no rule for this row of a cluster", row.Number)
	}
	if err != nil {
		return nil, err
	}
	return s.writes(), nil
}

// checkStops wants the stops of the row and variant, and in a clean run none.
func (s *story) checkStops(variant fired.Variant) error {
	want := map[fired.Variant][]string{fired.Break: s.row.BreakOutages, fired.Twin: s.row.TwinOutages}[variant]
	var got []string
	for _, o := range s.outages() {
		got = append(got, o.What)
	}
	if !slices.Equal(got, want) {
		return fmt.Errorf("rule: etcd is stopped as the row says: row %d, %s wants the outages %q, "+
			"cluster.jsonl has %q", s.row.Number, variant, want, got)
	}
	return nil
}

// theCreate is the one confirmed create of the object.
func (s *story) theCreate(o object) (*request, error) {
	var creates []*request
	for _, r := range s.requests {
		if r.object == o && r.verb == verbCreate && r.sub == "" && r.confirmed {
			creates = append(creates, r)
		}
	}
	if len(creates) != 1 {
		return nil, fmt.Errorf("rule: %s was created once: the audit log has %d confirmed creates", o, len(creates))
	}
	return creates[0], nil
}
