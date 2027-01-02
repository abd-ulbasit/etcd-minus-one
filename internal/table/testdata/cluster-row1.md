## Row 1 in a cluster: No change is skipped

Workload: StatefulSet web gets a new template. This row is about one kind of workload, on one node, with one kind of store failure. It says nothing about others.

| Run | ID | etcd's checker |
|---|---|---|
| break 1 | r1-break-1 | Invented (not run: linearization) |
| break 2 | r1-break-2 | pass |
| break 3 | r1-break-3 | pass |
| twin 1 | r1-twin-1 | pass |
| twin 2 | r1-twin-2 | pass |
| twin 3 | r1-twin-3 | pass |
| clean 1 | r1-clean-1 | pass |
| clean 2 | r1-clean-2 | pass |
| clean 3 | r1-clean-3 | pass |

| Run | Step | 1 | 5 | 6 | Every answer right | Rollout at the end | Pods at the end | Restarts not judged |
|---|---|---|---|---|---|---|---|---|
| break 1 | 1 | no | yes | yes | not to the end of the step | updatedReplicas 1 of 2 wanted | keep: Running, runs on the node | none |
| break 1 | 2 | yes | yes | yes | after 1m15s | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node; web-0: not listed, runs on the node; web-1: Pending, not Ready, does not run on the node | scheduler a new attempt |
| break 1 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| break 2 | 1 | no | yes | yes | not to the end of the step | updatedReplicas 1 of 2 wanted | keep: Running, runs on the node | none |
| break 2 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| break 2 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| break 3 | 1 | no | yes | yes | not to the end of the step | updatedReplicas 1 of 2 wanted | keep: Running, runs on the node | none |
| break 3 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| break 3 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 1 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 1 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 1 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 2 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 2 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 2 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 3 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 3 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| twin 3 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 1 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 1 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 1 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 2 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 2 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 2 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 3 | 1 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 3 | 2 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |
| clean 3 | 3 | yes | yes | yes | within 10 seconds | updatedReplicas 2 of 2 wanted | keep: Running, runs on the node | none |

Who noticed: alerts before the restart of the API server: MadeFired (9 of 9 runs gave an answer).

That restart came 23 minutes or more after the last request or outage, in each of the nine runs of this row.

This cluster loads 35 of the 140 alerts of the chart, those that read kube-state-metrics. At most 20 of them can fire in this row before that restart. An alert that is not loaded, or cannot fire, is no witness.

Alerts that fired before the restart of the API server:

~~~text
alert MadeFired: noticed: 3 of 3 breaks, 0 of 3 twins, 0 of 3 clean runs
~~~

Pending in the last reading before the restart of the API server (pending is not fired):

~~~text
alert MadeWaiting, pending before the restart, not counted: 1 of 3 breaks, 0 of 3 twins, 0 of 3 clean runs
~~~

Alerts after a restart: 9 of 9 runs had data there (breaks 3 of 3, twins 3 of 3, clean runs 3 of 3).

Alerts that fired after a restart:

~~~text
alert MadeLate, after a restart, not counted: 2 of 3 breaks with data, 0 of 3 twins with data, 0 of 3 clean runs with data
~~~

Counters and lines of the API server's log, before its restart, of more breaks than twins and than clean runs:

~~~text
log W x.go:#] invented | line: noticed: 3 of 3 breaks, 0 of 6 other runs
metric made_total{a="b"}: noticed: 3 of 3 breaks, 0 of 6 other runs
  alerts of the chart that name it: MadeAlert
metric other_total: 2 of 3 breaks, 1 of 6 other runs
  no alert of the chart names it
~~~
