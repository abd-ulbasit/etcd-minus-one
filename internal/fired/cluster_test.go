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

// still is a watch that etcd does not end.
func still(stream int) edit {
	return closing(stream, func(c *record.Close) { *c = closedAt(stream, 9) })
}

// another is a stream from second t that ends OK at second end.
func another(t, end float64) edit {
	return add(openAt(40, get, t), endedOK(40, end))
}

func TestOneStopOfAClusterIsOneStop(t *testing.T) {
	oneStop := both(still(4), still(5))
	refusesRestore(t, []planted{
		// A call was answered between the ends, which without a cluster makes two stops of it.
		{"one stop", 7, Break, oneStop, twice},
		{"one stop", 7, Twin, oneStop, twice},
		// A stream that was open at the first end hides every stop before its close.
		{"open past the second stop", 7, Twin, another(1.5, 6.5), twice},
		{"opened as the first stream ended", 7, Twin, another(2, 6.5), twice},
		{"never closed", 7, Twin, add(openAt(40, methodWatch, 1.5)), twice},
		{"never closed, two stops of one stream each", 7, Twin,
			both(both(still(2), still(3)), both(still(5), add(openAt(40, methodWatch, 1.5)))), twice},
		{"the last call began as the last stream closed", 7, Break,
			both(without1(30), add(short(30, 6.004, 6.1, read(ghostPod), record.CallAnswer{Revision: 4, Accepted: true})...)),
			twice},
		{"a stop in a clean run", 7, Clean, add(stoppedWatch(6, 5, 5.5)...), "etcd did not stop"},
		{"no create of the Pod", 7, Twin, asks(20, onKey(keep)), "the call of a create"},
		{"the ConfigMap in its place", 7, Twin, asks(20, onKey(ghost)), "the call of a create"},
		{"a lower revision", 7, Twin, told(30, shows(4, 4)), noneLow},
		{"no lower revision", 7, Break, told(30, shows(7, 6)), lower},
	})
	acceptsRestore(t, []planted{
		{"open until the stop was over", 7, Twin, another(1.5, 2.5), ""},
		// The call that began first after the stop need not be the one answered first.
		{"a call answered only after the second stop", 7, Twin,
			both(without1(11), add(short(11, 2.5, 6.5, read(keep), said(4))...)), ""},
		{"opened after the first end and closed late", 7, Twin, another(2.001, 6.5), ""},
		// It was opened at the stopping etcd and ends last, before any call succeeded again.
		{"a late watch of the stopping etcd", 7, Twin, add(openAt(6, methodWatch, 2.001),
			plain(6, record.DirRequest, 1, 2.002), answer(6, 1, 2.003, 3), down(6, 2.009)), ""},
	})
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
