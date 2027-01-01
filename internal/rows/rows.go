// Package rows is the one table of the nine rows: which flag breaks a row, on what, how late its twin
// is, the name etcd's checker must give, and what the client does. It is the judge's table, taken from
// docs/milestones/1.md and 2.md. Cluster is a second table, of the four rows of a whole cluster.
//
// It exists so that the parts of the judge ask one place what a row is. If it were wrong, a run could be
// judged against the wrong break: the checker's answer for one promise would be accepted for another,
// or a twin would pass for a row it never exercised.
package rows

import (
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Step is one thing the client does on ghost or on a list, between watching and the second client.
type Step string

// The steps. The updates of keep are not listed: those of every row, and the 5 before the create and the
// 20 after the copy is put back that row 7 has of its own (docs/milestones/2.md).
const (
	Create     Step = "create"
	Update     Step = "update"
	Delete     Step = "delete"
	Get        Step = "get"
	TwoUpdates Step = "two updates" // two clients patch different fields, half a second apart
	PutBack    Step = "put back"    // etcd's folder is replaced by a copy; the clean run does not do it
	PageOne    Step = "page one"    // page two is then asked in every round
)

// Row is one row of the table. A clean run has no flag and no outage.
type Row struct {
	Number int
	// Flag and Target are what minus is started with, the same in run A and run B. Row 7 has neither.
	Flag, Target string
	// Late is what -late says in the twin. Row 7 has none: its twin differs in the second outage.
	Late time.Duration
	// Name is what etcd's checker must say about the break.
	Name  string
	Steps []Step
	// The times etcd is stopped, in order, as an outage line names them. Only row 7 has any.
	BreakOutages, TwinOutages []string
}

const (
	ghost = "/registry/configmaps/default/ghost"
	late  = 2 * time.Second

	linearization = "linearization"
)

// All returns the rows in order. Each call gives new values, so no caller can change the table.
func All() []Row {
	return []Row{
		row(1, record.FlagSkipChange, "DELETE:"+ghost, "Reliable", Delete),
		row(2, record.FlagSwapChange, "UPDATE:"+ghost, "Ordered", Update, Delete),
		row(3, record.FlagDoubleChange, "CREATE:"+ghost, "Unique", Create),
		row(4, record.FlagEarlyProgress, "CREATE:"+ghost, "Bookmarkable", Create),
		row(5, record.FlagDropCondition, "UPDATE:"+ghost, linearization, TwoUpdates),
		row(6, record.FlagLoseWrite, "CREATE:"+ghost, linearization, Create),
		{Number: 7, Name: linearization, Steps: []Step{Create, PutBack},
			BreakOutages: []string{record.WhatCopy, record.WhatPutBackOld},
			TwinOutages:  []string{record.WhatCopy, record.WhatPutBackNow}},
		row(8, record.FlagAnswerCompacted, "/registry/configmaps/", linearization, PageOne, Update),
		row(9, record.FlagStaleRead, "UPDATE:"+ghost, linearization, Update, Get),
	}
}

// row is a row with a flag: all of them have the same delay in the twin and no outage.
func row(number int, flag, target, name string, steps ...Step) Row {
	return Row{Number: number, Flag: flag, Target: target, Late: late, Name: name, Steps: steps}
}

// ByNumber returns the row with this number.
func ByNumber(number int) (Row, error) {
	all := All()
	i := slices.IndexFunc(all, func(r Row) bool { return r.Number == number })
	if i < 0 {
		return Row{}, fmt.Errorf("looking up row %d: there is no such row", number)
	}
	return all[i], nil
}
