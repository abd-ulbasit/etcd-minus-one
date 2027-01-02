## The second table: rows 1, 4, 5 and 7 in a whole cluster

**No watch of ours was judged in the cluster.** So this table does not show directly whether a watch
missed a change, got one twice or got them in another order. The first table does, for one API server.
These are results in our runs.

- One node, made by kind. Kubernetes v1.37.0 and etcd 3.7.0. All runs were built from commit c0ffee1.
- Each run has three steps: at least 23 minutes after the last request or outage, then a restart of the
  API server and 5m0s, then a restart of the kubelet and 5m0s more.
- Clean-ups: a run is accepted only if the API server cleaned up old history twice before its
  restart, between 4m55s and 6m0s apart.
- Every row has three breaks, three twins (the same disturbance, without breaking the promise) and
  three clean runs. "In all 3" means that all three showed it.
- A time is to the first round of reads from which on every answer of the step was right. In step 1 it
  is from the end of the last request or outage, in steps 2 and 3 from when the restarted program was
  ready again. For this time every answer counts, also one given too early to be judged.
  A time below 10 seconds is given as "within 10 seconds".
- Who noticed: the alerts that fired before the restart of the API server, and the
  counters and lines of the API server's log that grew there. What was still pending then is listed.
- "Wanted" in a rollout is the number in the object itself at that time. What somebody asked for is
  question 5.

What was looked at: Signals are counters of the API server that grew, warning or error lines of its log, and alerts that fired, between the first request of the row and the restart of the API server. Pending is not fired. Every alert that fired is listed. Apart and not counted are those that fired after a restart, and those pending at the restart: some wait longer than the time looked at. A run with a gap in the data of Prometheus, or without our own rule firing, gives no answer about alerts. Gauges are not looked at, and only counters named _total or _count are. An alert that reads a metric of the API server only through a recording rule is not listed as naming it.

The questions, answered yes, no or cannot judge:

- **1:** Does every get and list include all writes that were confirmed before it was asked for?
- **5:** Does the node run exactly the Pods that the confirmed requests ask for, each with the right mark?
- **6:** Do get and list agree, and does the node run exactly the Pods that they show as running?

| Row | etcd promises | Workload | Step 1, breaks | Step 2, breaks | Step 3, breaks | Twins | Who noticed |
|---|---|---|---|---|---|---|---|
| 1 | No change is skipped | StatefulSet web gets a new template | 1 no, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | yes to all in all 3 | alerts before the restart of the API server: MadeFired (9 of 9 runs gave an answer); pending in the last reading before the restart of the API server: MadeWaiting; log lines that only every break wrote: 1; counters that only every break raised: made_total |
| 4 (a twin answered no) | 'You are up to date' is true when it is said | ConfigMap ghost is created, then the Pod reader that mounts it | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | runs disagree: yes to all; step 1: 1 yes, 5 yes, 6 yes, step 2: 1 yes, 5 yes, 6 no, step 3: 1 yes, 5 yes, 6 yes; yes to all | not compared: a twin answered no |
| 5 (breaks disagree) | A conditional write fails if the object changed first | Deployment web gets a new template and, half a second apart, another number of replicas | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | runs disagree: 1 yes, 5 yes, 6 yes; 1 yes, 5 no, 6 yes; 1 yes, 5 yes, 6 yes | yes to all in all 3 | no alert that every break and no other run raised before the restart of the API server (9 of 9 runs gave an answer) |
| 7 | The revision number never goes back | ConfigMap count is updated and the Pod ghost created after a copy of etcd's data was made | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | 1 yes, 5 yes, 6 yes in all 3 | yes to all in all 3 | no answer about alerts: 8 of 9 runs gave one (breaks 3 of 3, twins 2 of 3, clean runs 3 of 3) |
