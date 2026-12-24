package storejudge

import (
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
)

// What Expect wants for each name, written out by hand from issue 62:
// assumptions, linearization, watch, serializable.
var table = []Result{
	{Passed, Passed, Passed, Passed, "pass"},
	{Passed, Passed, Failed, Passed, "Ordered"},
	{Passed, Passed, Failed, Passed, "Unique"},
	{Passed, Passed, Failed, Passed, "Bookmarkable"},
	{Passed, Passed, Failed, Passed, "Reliable"},
	{Passed, Failed, NotRun, NotRun, "linearization"},
}

// One change of one status, or of the name, must be refused. So each line is wanted exactly.
func TestExpectWantsEveryPartOfItsLine(t *testing.T) {
	for _, line := range table {
		if err := Expect(line, line.Name); err != nil {
			t.Errorf("%s: %v", line.Name, err)
		}
		for part := range 4 {
			for _, status := range []Status{Passed, Failed, TimedOut, NotRun, ""} {
				got := line
				parts := []*Status{&got.Assumptions, &got.Linearization, &got.Watch, &got.Serializable}
				if *parts[part] == status {
					continue
				}
				*parts[part] = status
				if Expect(got, line.Name) == nil {
					t.Errorf("%s: accepted %+v", line.Name, got)
				}
			}
		}
		for _, other := range table {
			got := line
			got.Name = other.Name
			if other.Name != line.Name && Expect(got, line.Name) == nil {
				t.Errorf("%s: accepted the name %s", line.Name, other.Name)
			}
		}
	}
}

// etcd names more than the table does, and a row never asks for those.
func TestExpectRefusesANameThatIsNotInTheTable(t *testing.T) {
	for _, name := range []string{"", "Filter", "Atomic", "Resumable", "IsCreate", "PrevKV", "serializable",
		"assumptions", "not run", "timed out", "ordered", "Linearization"} {
		if err := CheckExpectation(name); err == nil {
			t.Errorf("%q can be expected", name)
		}
		if Expect(Result{Passed, Passed, Failed, Passed, name}, name) == nil {
			t.Errorf("%q was accepted", name)
		}
	}
}

func TestEveryNameOfTheRowsCanBeExpected(t *testing.T) {
	for _, row := range rows.All() {
		if err := CheckExpectation(row.Name); err != nil {
			t.Errorf("row %d: %v", row.Number, err)
		}
	}
}

// The verdicts of etcd's real checker on the damaged histories fit the lines of the table.
func TestJudgedHistoriesMeetTheirLine(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range cases {
		if CheckExpectation(c.want.Name) != nil || c.name == "whole" {
			continue
		}
		r := history()
		c.damage(r)
		got, err := Judge(r.reports(), r.stored)
		if err == nil {
			err = Expect(got, c.want.Name)
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		seen[c.want.Name] = true
	}
	for _, line := range table {
		if !seen[line.Name] {
			t.Errorf("no history gives %s", line.Name)
		}
	}
}

// etcd checks nothing further after a failed linearization, so with a log that was never read the
// verdict would look just like a break of linearization.
func TestAFailedLinearizationNeedsEtcdsLog(t *testing.T) {
	r := history()
	r.writer.KeyValue = append(r.writer.KeyValue, lateRead(0, 1))
	got, err := Judge(r.reports(), r.stored)
	if err != nil || Expect(got, "linearization") != nil {
		t.Fatalf("with the log: %v\n%s", err, got)
	}
	got, err = Judge(r.reports(), nil)
	if err == nil || !strings.Contains(err.Error(), "no requests") {
		t.Errorf("without the log: got %v\n%s", err, got)
	}
}
