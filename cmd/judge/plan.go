package main

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

const pass = "pass"

// plan is which traffic this run makes and which name it must end with.
type plan struct {
	row         rows.Row
	variant     fired.Variant // empty without -row, as the lab scripts from before the table call us
	expect      string
	etcdCommand string
	cluster     *rows.ClusterRow // nil but for a row of a cluster
	key         string           // what the part of a cluster row writes, empty for the other rows
}

// plan reads the flags that say what is run. Two ways are kept apart: without -row it is row 1, as
// lab/baseline.sh calls it, and lab/rows.sh uses -row with -variant, which takes the name from internal/rows.
// -cluster-row is -row for the four rows of a whole cluster.
func (o options) plan() (plan, error) {
	if o.row == "" && o.clusterRow == "" {
		return o.planWithoutRow()
	}
	p, err := o.tableRow()
	if err != nil {
		return plan{}, err
	}
	p.variant, p.expect, p.etcdCommand = fired.Variant(o.variant), pass, o.etcdCommand
	switch p.variant {
	case fired.Break:
		p.expect = p.row.Name
	case fired.Twin, fired.Clean:
	default:
		return plan{}, fmt.Errorf("%s needs -variant break, twin or clean, got %q", o.rowFlag(), o.variant)
	}
	return p, p.check(o)
}

// tableRow looks the row up in the table that its flag names.
func (o options) tableRow() (plan, error) {
	if o.row != "" && o.clusterRow != "" {
		return plan{}, errors.New("-row and -cluster-row name rows of two tables, so they cannot go together")
	}
	number, err := strconv.Atoi(o.row + o.clusterRow)
	if err != nil {
		return plan{}, fmt.Errorf("reading %s: %w", o.rowFlag(), err)
	}
	if o.clusterRow != "" {
		return clusterPlan(number)
	}
	row, err := rows.ByNumber(number)
	return plan{row: row}, err
}

// rowFlag is the flag that named the row, as it was given.
func (o options) rowFlag() string {
	if o.clusterRow != "" {
		return fmt.Sprintf("-cluster-row %s", o.clusterRow)
	}
	return fmt.Sprintf("-row %s", o.row)
}

// names says how a message names the row and the flag that chose it: a row of each table has the
// same number.
func (p plan) names() (row, flag string) {
	if p.cluster != nil {
		return fmt.Sprintf("cluster row %d", p.row.Number), "-cluster-row"
	}
	return fmt.Sprintf("row %d", p.row.Number), "-row"
}

// check refuses the flags that contradict a row, before anything is sent.
func (p plan) check(o options) error {
	restarts := len(p.row.BreakOutages) > 0
	row, flag := p.names()
	switch {
	case o.expect != "":
		return fmt.Errorf("with %s the name comes from internal/rows, so -expect cannot go with it", flag)
	// A saved folder does not say which row it is of, and some rows have the same traffic.
	case o.load != "":
		return fmt.Errorf("-load cannot go with %s: nothing shows that the saved folder is of that row", flag)
	case o.etcdCommand != "" && (!restarts || p.variant == fired.Clean):
		seven := "row 7" // the one that stops etcd, in both tables
		if p.cluster != nil {
			seven = "cluster " + seven
		}
		return fmt.Errorf("-etcd-command is only run by the break and twin of %s, so it would be ignored", seven)
	case o.etcdCommand == "" && restarts && p.variant != fired.Clean:
		return fmt.Errorf("the %s of %s stops etcd, so it needs -etcd-command", p.variant, row)
	}
	return nil
}

func (o options) planWithoutRow() (plan, error) {
	switch {
	case o.variant != "":
		return plan{}, errors.New("-variant says which run of a row this is, so it needs -row or -cluster-row")
	case o.etcdCommand != "":
		return plan{}, errors.New("-etcd-command is only run by row 7, so it needs -row 7 or -cluster-row 7")
	}
	row, err := rows.ByNumber(1)
	if err != nil {
		return plan{}, err
	}
	p := plan{row: row, expect: o.expect}
	if p.expect == "" {
		p.expect = pass
	}
	return p, storejudge.CheckExpectation(p.expect)
}

// outages are the steps of lab/etcd.sh that the traffic takes, in order. A clean run takes none.
func (p plan) outages() []string {
	switch p.variant {
	case fired.Break:
		return p.row.BreakOutages
	case fired.Twin:
		return p.row.TwinOutages
	}
	return nil
}
