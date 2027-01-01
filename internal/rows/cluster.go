package rows

import (
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// The second table: the four rows of a whole cluster, from docs/milestones/3.md. It is apart from
// All, because a row of a cluster has another target and other steps than the row of the same number
// on one API server. A mix of the two would judge a cluster run by the wrong situation.

// The steps that only a cluster row has. Create, Update, TwoUpdates and PutBack mean what they mean
// in All, for the object of the row. A clean run does neither Copy nor PutBack.
const (
	Marker    Step = "marker"     // GO is created, which -after waits for
	Copy      Step = "copy"       // etcd's folder is copied, for PutBack
	CreatePod Step = "create pod" // row 4's reader, row 7's ghost
)

// ClusterRow is one row of milestone 3. A clean run has no flag and no outage.
type ClusterRow struct {
	Number int
	// Flag, Target and After are what minus is started with. Row 7 has none.
	Flag, Target, After string
	// Late is what -late says in the twin. Row 7 has none: its twin differs in the second outage.
	Late time.Duration
	// Name is what etcd's checker must say about the break in run A.
	Name  string
	Steps []Step
	// Object is the object of the row, which every round gets and lists.
	Object ClusterObject
	// Pods are the Pods that the confirmed requests ask for, each with its right mark.
	Pods []ClusterPod
	// The times etcd is stopped, in order, as an outage line names them. Only row 7 has any.
	BreakOutages, TwinOutages []string
}

// ClusterObject names one object.
type ClusterObject struct{ Resource, Name string }

// ClusterPod is one Pod the node must run, so two Pods that are alike are there twice. Name is ""
// where Kubernetes makes the name up: then the number of such Pods and their mark count.
type ClusterPod struct{ Name, Mark string }

const (
	marker = "/registry/configmaps/default/go"
	// The mark of the request that made an object, and of the one after it.
	firstMark, secondMark = "w1", "w2"
)

// Cluster returns the rows in order. Each call gives new values, so no caller can change the table.
func Cluster() []ClusterRow {
	// keep is there before every row and is never touched.
	keep := ClusterPod{"keep", firstMark}
	return []ClusterRow{
		{Number: 1, Flag: record.FlagSkipChange, Target: "UPDATE:/registry/pods/default/web-0", After: marker,
			Late: late, Name: "Reliable", Steps: []Step{Create, Marker, Update},
			Object: ClusterObject{record.ResourceStatefulSets, "web"},
			Pods:   []ClusterPod{keep, {"web-0", secondMark}}},
		{Number: 4, Flag: record.FlagEarlyProgress, Target: "CREATE:" + ghost,
			Late: late, Name: "Bookmarkable", Steps: []Step{Create, CreatePod},
			Object: ClusterObject{record.ResourceConfigMaps, "ghost"},
			Pods:   []ClusterPod{keep, {"reader", firstMark}}},
		{Number: 5, Flag: record.FlagDropCondition, Target: "UPDATE:/registry/deployments/default/web", After: marker,
			Late: late, Name: linearization, Steps: []Step{Create, Marker, TwoUpdates},
			Object: ClusterObject{record.ResourceDeployments, "web"},
			Pods:   []ClusterPod{keep, {"", secondMark}, {"", secondMark}}},
		{Number: 7, Name: linearization,
			Steps:  []Step{Create, Copy, Update, Update, Update, Update, Update, CreatePod, PutBack},
			Object: ClusterObject{record.ResourceConfigMaps, "count"},
			Pods:   []ClusterPod{keep, {"ghost", firstMark}},
			// The same outages as in milestone 2.
			BreakOutages: []string{record.WhatCopy, record.WhatPutBackOld},
			TwinOutages:  []string{record.WhatCopy, record.WhatPutBackNow}},
	}
}

// PodKey is the key of the Pod that a row makes beside keep, which is there before every row. Only
// a row that makes one named Pod has it: row 7, between its two stops.
func (r ClusterRow) PodKey() (string, error) {
	var names []string
	for _, pod := range r.Pods {
		if pod.Name != "keep" {
			names = append(names, pod.Name)
		}
	}
	if len(names) != 1 || names[0] == "" {
		return "", fmt.Errorf("rule: a row without a flag names one Pod beside keep: row %d names %q",
			r.Number, names)
	}
	return "/registry/pods/default/" + names[0], nil
}

// ClusterByNumber returns the row of a cluster with this number.
func ClusterByNumber(number int) (ClusterRow, error) {
	all := Cluster()
	i := slices.IndexFunc(all, func(r ClusterRow) bool { return r.Number == number })
	if i < 0 {
		return ClusterRow{}, fmt.Errorf("looking up row %d of a cluster: there is no such row", number)
	}
	return all[i], nil
}
