package fired

import (
	"reflect"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

func TestGoodLogsOfTheOtherClusterRowsPass(t *testing.T) {
	for _, variant := range []Variant{Break, Twin, Clean} {
		for number, l := range map[int]record.Log{4: goodRows[4][variant](), 7: goodRestore[variant]()} {
			mustBeWritable(t, string(variant), l)
			report, err := CheckCluster(l, clusterRow(number), variant)
			if err != nil {
				t.Errorf("row %d, %s: %v", number, variant, err)
			}
			if number == 7 && (report.Revision != 5 || report.FirstSeen != at(4)) {
				t.Errorf("row 7, %s: want the create of the Pod: %+v", variant, report)
			}
		}
	}
}

// refusesRestore plants each mistake alone into a good log of row 7.
func refusesRestore(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodRestore[c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		report, err := CheckCluster(l, clusterRow(7), c.variant)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s (%s): got %v, want the rule %q", c.name, c.variant, err, c.rule)
		}
		if !reflect.DeepEqual(report, Report{}) {
			t.Errorf("%s: a refused log must give no report, got %+v", c.name, report)
		}
	}
}

func acceptsRestore(t *testing.T, cases []planted) {
	t.Helper()
	for _, c := range cases {
		l := goodRestore[c.variant]()
		c.edit(&l)
		mustBeWritable(t, c.name, l)
		if _, err := CheckCluster(l, clusterRow(7), c.variant); err != nil {
			t.Errorf("%s (%s): %v", c.name, c.variant, err)
		}
	}
}

// The two stops are where the row has them, and the create of the Pod between them.
func TestRow7OfAClusterWantsBothStopsAroundTheCreate(t *testing.T) {
	refusesRestore(t, []planted{
		{"one stop", 7, Break, both(still(4), still(5)), twice},
		{"one stop", 7, Twin, both(still(4), still(5)), twice},
		{"a stop in a clean run", 7, Clean, add(stoppedWatch(6, 5, 5.5)...), "etcd did not stop"},
		{"the create before the first stop", 7, Break, early(1.5), firstStop},
		{"the create before the first stop", 7, Twin, early(1.5), firstStop},
		{"the create asked as etcd stopped first", 7, Twin, early(2), firstStop},
		{"no create of the Pod", 7, Twin, asks(20, onKey(keep)), "the call of a create"},
		{"the ConfigMap in its place", 7, Twin, asks(20, onKey(ghost)), "the call of a create"},
		{"a lower revision", 7, Twin, told(30, shows(4, 4)), noneLow},
		{"no lower revision", 7, Break, told(30, shows(7, 6)), lower},
	})
	acceptsRestore(t, []planted{
		// The call that began first after the stop need not be the one answered first.
		{"a call answered only after the second stop", 7, Twin,
			both(without1(11), add(short(11, 2.5, 6.5, read(keep), said(4))...)), ""},
		{"the create asked just after the first stop", 7, Twin, early(2.000001), ""},
	})
}

const firstStop = "etcd stopped the first time before the create was asked"

// early moves the create of the Pod to second t.
func early(t float64) edit {
	return both(without1(20), add(short(20, t, 4.1, put(ghostPod, 0), said(5))...))
}

// still is a watch that etcd does not end.
func still(stream int) edit {
	return closing(stream, func(c *record.Close) { *c = closedAt(stream, 9) })
}

// The setting, the target and the delay are those of the row that is given.
func TestCheckClusterTakesTheRowItIsGiven(t *testing.T) {
	belong := "the flag, target and delay belong to the variant"
	r := clusterRow(4)
	r.Target = "CREATE:" + keep
	if _, err := CheckCluster(goodRows[4][Break](), r, Break); err == nil || !strings.Contains(err.Error(), belong) {
		t.Errorf("another target: %v", err)
	}
	r = clusterRow(4)
	r.Late /= 2
	if _, err := CheckCluster(goodRows[4][Twin](), r, Twin); err == nil || !strings.Contains(err.Error(), belong) {
		t.Errorf("another delay: %v", err)
	}
}

func TestCheckClusterRefusesWhatNoRuleFits(t *testing.T) {
	noRule, onePod := "there is a rule for this row of a cluster", "names one Pod beside keep"
	keepPod := rows.ClusterPod{Name: "keep"}
	change := func(number int, f func(*rows.ClusterRow)) rows.ClusterRow {
		r := clusterRow(number)
		f(&r)
		return r
	}
	for name, c := range map[string]struct {
		row  rows.ClusterRow
		rule string
	}{
		"another flag that waits":   {change(1, func(r *rows.ClusterRow) { r.Flag = record.FlagLoseWrite }), noRule},
		"skip-change without after": {change(1, func(r *rows.ClusterRow) { r.After = "" }), noRule},
		"early-progress with after": {change(4, func(r *rows.ClusterRow) { r.After = goKey }), noRule},
		"no flag with after":        {change(7, func(r *rows.ClusterRow) { r.After = goKey }), noRule},
		"only keep":                 {change(7, func(r *rows.ClusterRow) { r.Pods = []rows.ClusterPod{keepPod} }), onePod},
		"a Pod without a name":      {change(7, func(r *rows.ClusterRow) { r.Pods[1].Name = "" }), onePod},
		"two Pods": {change(7, func(r *rows.ClusterRow) {
			r.Pods = append(r.Pods, rows.ClusterPod{Name: "other"})
		}), onePod},
	} {
		_, err := CheckCluster(goodRestore[Twin](), c.row, Twin)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: got %v, want the rule %q", name, err, c.rule)
		}
	}
	_, err := CheckCluster(skipBreak(), clusterRow(1), "late")
	if err == nil || !strings.Contains(err.Error(), "want break, twin or clean") {
		t.Errorf("another variant: %v", err)
	}
}
