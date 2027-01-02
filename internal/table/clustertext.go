package table

// The text of the second table above its rows, and its summary. It holds nothing but what is in the
// verdicts and in the two files of alerts, so the same runs give the same bytes on every machine.

import (
	"fmt"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/agree"
	"github.com/abd-ulbasit/etcd-minus-one/internal/clusterverdict"
	"github.com/abd-ulbasit/etcd-minus-one/internal/noticed"
)

// workloads says, by row, what was done in the cluster. It is written by hand from the table of
// docs/milestones/3.md, and a test holds the objects against those of package rows.
var workloads = map[int]string{
	1: "StatefulSet web gets a new template",
	4: "ConfigMap ghost is created, then the Pod reader that mounts it",
	5: "Deployment web gets a new template and, half a second apart, another number of replicas",
	7: "ConfigMap count is updated and the Pod ghost created after a copy of etcd's data was made",
}

// rightSoon is the shortest time that is told in seconds. The client looks in rounds, so a shorter
// time says more about its pace than about the cluster.
const rightSoon = "within 10 seconds"

const clusterHead = `## The second table: rows 1, 4, 5 and 7 in a whole cluster

**No watch of ours was judged in the cluster.** So this table does not show directly whether a watch
missed a change, got one twice or got them in another order. The first table does, for one API server.
These are results in our runs.

- One node, made by kind. Kubernetes %s and etcd %s. All runs were built from commit %s.
- Each run has three steps: at least %d minutes after the last request or outage, then a restart of the
  API server and %s, then a restart of the kubelet and %s more.
- Clean-ups: a run is accepted only if the API server cleaned up old history twice before its
  restart, between %s and %s apart.
- Every row has three breaks, three twins (the same disturbance, without breaking the promise) and
  three clean runs. "In all 3" means that all three showed it.
- A time is to the first round of reads from which on every answer of the step was right. In step 1 it
  is from the end of the last request or outage, in steps 2 and 3 from when the restarted program was
  ready again. For this time every answer counts, also one given too early to be judged.
  A time below 10 seconds is given as "%s".
- Who noticed: the alerts that fired before the restart of the API server, and the
  counters and lines of the API server's log that grew there. What was still pending then is listed.
- "Wanted" in a rollout is the number in the object itself at that time. What somebody asked for is
  question 5.

What was looked at: %s

The questions, answered yes, no or cannot judge:

- **1:** Does every get and list include all writes that were confirmed before it was asked for?
- **5:** Does the node run exactly the Pods that the confirmed requests ask for, each with the right mark?
- **6:** Do get and list agree, and does the node run exactly the Pods that they show as running?

`

func clusterMarkdown(judged []clusterverdict.Row, counts map[int]alertCounts) string {
	var b strings.Builder
	first := judged[0]
	fmt.Fprintf(&b, clusterHead, first.Kubernetes, first.Etcd, first.Commit, watchedMinutes(judged...), fiveMinutes, fiveMinutes,
		agree.CleanupLow, agree.CleanupHigh, rightSoon, noticed.ClusterNote())
	b.WriteString("| Row | etcd promises | Workload | Step 1, breaks | Step 2, breaks | Step 3, breaks | Twins | " +
		"Who noticed |\n|---|---|---|---|---|---|---|---|\n")
	for _, row := range judged {
		b.WriteString(clusterSummary(row))
	}
	for _, row := range judged {
		b.WriteString(clusterSection(row, counts[row.Row]))
	}
	return b.String()
}

func clusterSummary(row clusterverdict.Row) string {
	var marks []string
	if len(row.Disagreements) > 0 {
		marks = append(marks, "breaks disagree")
	}
	who := noticedCell(row)
	if !row.Accepted {
		marks = append(marks, "a twin answered no")
		who = "not compared: a twin answered no"
	}
	number := fmt.Sprint(row.Row)
	if len(marks) > 0 {
		number += " (" + strings.Join(marks, ", ") + ")"
	}
	line := []string{number, promises[row.Row], workloads[row.Row]}
	for step := range 3 {
		line = append(line, stepCell(row, step))
	}
	return cells(append(line, twinCell(row), who)...)
}
