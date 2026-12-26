# What a cluster does without each of nine etcd promises

You may want to predict first: [the notebook](NOTEBOOK.md). The answers start below.

`make table` writes this file from the run folders. Do not edit it by hand. These are results in our runs.

- Versions: Kubernetes v1.37.0, as the metrics of each run say. The run folders do not record the version of etcd.
  The lab takes etcd from the same download as the API server, and for 1.37.0 that is etcd 3.7.0 ([measured](PRD.md#evidence)). All runs were built from commit f9803e1e1bf92df2f675156451ecd49b66a0c041.
- Clean-ups: verdict agree accepts a run only if the API server cleaned up old history twice, between 4m55s and 6m0s apart.
- Restart: the API server is restarted at least 20m0s after the change.
- Every row has three breaks, three twins (the same disturbance, without breaking the promise) and three clean runs.
  "In all 3" means that all three showed it. Where they differ, they are listed as run 1, 2 and 3 of the row's section.
- A time is from the confirmed change to the first round of reads from which on every round was right. It is what
  our client saw at its polling interval: it reads every 1s for the first 1m0s after the row's steps and after the
  restart, and every 10s in between.
- Who noticed: a counter or a line of the API server's log, and the default alerts that name the counter.
  Not everything was looked at. Each row's section says what was left out.

The questions, answered yes, no or cannot judge:

1. Does every answer include all writes that were confirmed before it was asked for?
2. When the workload is quiet, do get, list and both watches agree?
3. Did the watch opened before the break see each change in order, exactly once? It ends at the restart.
4. Row 8 only: is page two the rest of the list as at page one, or refused as expired?

## The table

| Row | etcd promises | etcd's checker, breaks | 1 | 2 | 3 | 4 | Healing, breaks | Twins | Who noticed |
|---|---|---|---|---|---|---|---|---|---|
| 1 | No change is skipped | Reliable (not run: PrevKV) in all 3 | no in all 3 | no in all 3 | no in all 3 | not asked | healed by the restart in all 3, after 21m20.675s, 21m3.883s, 21m2.577s | yes to all in all 3 | log: 1 line; metrics: apiserver_storage_consistency_checks_total; alerts: none |
| 2 | Changes arrive in order | Ordered (not run: Unique, Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) in all 3 | no in all 3 | no in all 3 | no in all 3 | not asked | healed by the restart in all 3, after 21m15.665s, 21m12.198s, 21m2.746s | yes to all in all 3 | log: 1 line; metrics: apiserver_storage_consistency_checks_total; alerts: none |
| 3 | Each change arrives once | Unique (not run: Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) in all 3 | yes in all 3 | yes in all 3 | no in all 3 | not asked | no get or list was wrong in all 3 | yes to all in all 3 | no signal that every break and no other run raised |
| 4 | 'You are up to date' is true when it is said | Bookmarkable (not run: Resumable, IsCreate, Reliable, PrevKV) in all 3 | no in all 3 | no in all 3 | yes in all 3 | not asked | healed by the restart in all 3, after 21m14.778s, 21m21.316s, 21m7.29s | yes to all in all 3 | no signal that every break and no other run raised |
| 5 | A conditional write fails if the object changed first | linearization (not run: watch, serializable) in all 3 | no in all 3 | yes in all 3 | yes in all 3 | not asked | not healed in all 3 | yes to all in all 3 | no signal that every break and no other run raised |
| 6 | A confirmed write is stored | linearization (not run: watch, serializable) in all 3 | no in all 3 | yes in all 3 | no in all 3 | not asked | not healed in all 3 | yes to all in all 3 | no signal that every break and no other run raised |
| 7 | The revision number never goes back | linearization (not run: watch, serializable) in all 3 | no in all 3 | no in all 3 | no in all 3 | not asked | not healed in all 3 | yes to all in all 3 | log: 1 line; metrics: apiserver_storage_consistency_checks_total, etcd_request_errors_total; alerts: none |
| 8 | A read from cleaned-up history is refused | linearization (not run: watch, serializable) in all 3 | yes in all 3 | yes in all 3 | yes in all 3 | no in all 3 | not healed in all 3 | yes to all in all 3 | no signal that every break and no other run raised |
| 9 | A read shows the latest confirmed write | linearization (not run: watch, serializable) in all 3 | no in all 3 | yes in all 3 | yes in all 3 | not asked | cannot say in all 3 | yes to all in all 3 | no signal that every break and no other run raised |

## Row 1: No change is skipped

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 1e9eb4d4cd3c | Reliable (not run: PrevKV) | no | no | no | not asked | healed by the restart, after 21m20.675s |
| break 2 | 20ab4f67fdd7 | Reliable (not run: PrevKV) | no | no | no | not asked | healed by the restart, after 21m3.883s |
| break 3 | e0f6295f68a0 | Reliable (not run: PrevKV) | no | no | no | not asked | healed by the restart, after 21m2.577s |
| twin 1 | 1453bfe409a8 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | 215a9989851e | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | aeac3881c699 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 187f2209fc28 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 7dce795875a4 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | 8e136cc4ccaa | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the delete and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

Signals of more breaks than twins and than clean runs:

~~~text
log E checker.go:#] "Cache consistency check failed" group="" resource="configmaps" resourceVersion="#" etcdDigest="#" cacheDigest="#" diffDetail={"Index":#,"CacheItem":{"Namespace":"default","Name":"ghost","RV":"#"},"EtcdItem":{"Namespace":"default","Name":"keep","RV":"#"}}: noticed: 3 of 3 breaks, 0 of 6 other runs
metric apiserver_storage_consistency_checks_total{group="",resource="configmaps",status="failure"}: noticed: 3 of 3 breaks, 0 of 6 other runs
  no default alert names it
~~~

## Row 2: Changes arrive in order

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 67e5c5d39d9a | Ordered (not run: Unique, Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | no | no | no | not asked | healed by the restart, after 21m15.665s |
| break 2 | 9d76e95fd2ef | Ordered (not run: Unique, Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | no | no | no | not asked | healed by the restart, after 21m12.198s |
| break 3 | dec770b61a14 | Ordered (not run: Unique, Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | no | no | no | not asked | healed by the restart, after 21m2.746s |
| twin 1 | 0cf50cb6f864 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | 254cc5ee86ea | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | 52d023eb2222 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 5095cae611b1 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 9c6c3d521033 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | b16bbb3a55c9 | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the update and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

Signals of more breaks than twins and than clean runs:

~~~text
log E checker.go:#] "Cache consistency check failed" group="" resource="configmaps" resourceVersion="#" etcdDigest="#" cacheDigest="#" diffDetail={"Index":#,"CacheItem":{"Namespace":"default","Name":"ghost","RV":"#"},"EtcdItem":{"Namespace":"default","Name":"keep","RV":"#"}}: noticed: 3 of 3 breaks, 0 of 6 other runs
metric apiserver_storage_consistency_checks_total{group="",resource="configmaps",status="failure"}: noticed: 3 of 3 breaks, 0 of 6 other runs
  no default alert names it
~~~

## Row 3: Each change arrives once

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 0bfd66223bf2 | Unique (not run: Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | yes | yes | no | not asked | no get or list was wrong |
| break 2 | 512fcf97d997 | Unique (not run: Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | yes | yes | no | not asked | no get or list was wrong |
| break 3 | b3fe6d34a243 | Unique (not run: Atomic, Bookmarkable, Resumable, IsCreate, Reliable, PrevKV) | yes | yes | no | not asked | no get or list was wrong |
| twin 1 | 586da541a41c | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | 65947f616be6 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | f1c04ad5665e | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 1e0c54780aa0 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 42b9d20c6771 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | 739dfeb7c21c | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the create and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.

## Row 4: 'You are up to date' is true when it is said

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 08c49f82f040 | Bookmarkable (not run: Resumable, IsCreate, Reliable, PrevKV) | no | no | yes | not asked | healed by the restart, after 21m14.778s |
| break 2 | 23fb01eaab57 | Bookmarkable (not run: Resumable, IsCreate, Reliable, PrevKV) | no | no | yes | not asked | healed by the restart, after 21m21.316s |
| break 3 | 4cce6f1d81c7 | Bookmarkable (not run: Resumable, IsCreate, Reliable, PrevKV) | no | no | yes | not asked | healed by the restart, after 21m7.29s |
| twin 1 | 4bd552f6b42c | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | 879030e07f4e | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | fff7d5fb0247 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 159b5c86bfc4 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 6bfeb5b3da90 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | e9c7e7131141 | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the create and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.

## Row 5: A conditional write fails if the object changed first

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 08dbd2cc7d90 | linearization (not run: watch, serializable) | no | yes | yes | not asked | not healed |
| break 2 | be510a12197f | linearization (not run: watch, serializable) | no | yes | yes | not asked | not healed |
| break 3 | e346e0001b3d | linearization (not run: watch, serializable) | no | yes | yes | not asked | not healed |
| twin 1 | 3d98b533cac7 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | 45435c384da8 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | cfd00409049f | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 41558be6c73d | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | cccc9c46669d | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | d681f0cef796 | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the update and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.

## Row 6: A confirmed write is stored

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 094f5a7967d4 | linearization (not run: watch, serializable) | no | yes | no | not asked | not healed |
| break 2 | 7ebd22ab3c97 | linearization (not run: watch, serializable) | no | yes | no | not asked | not healed |
| break 3 | df71c4759554 | linearization (not run: watch, serializable) | no | yes | no | not asked | not healed |
| twin 1 | 64e006006e45 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | b9be070b076a | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | f9bd7f824f10 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 39b5183dd941 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 4b8f7531f08b | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | 6b0b6026f71a | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the create and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.

## Row 7: The revision number never goes back

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 80048e3a39b2 | linearization (not run: watch, serializable) | no | no | no | not asked | not healed |
| break 2 | 86a57daf0d16 | linearization (not run: watch, serializable) | no | no | no | not asked | not healed |
| break 3 | b2ed4b740267 | linearization (not run: watch, serializable) | no | no | no | not asked | not healed |
| twin 1 | 0768d15a5d83 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | ab3884bec5e2 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | dfdfa798efde | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 73315ba7c8da | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | db72b291c1ed | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | f60056b9f68e | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the create and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

Signals of more breaks than twins and than clean runs:

~~~text
log E checker.go:#] "Cache consistency check failed" group="" resource="configmaps" resourceVersion="#" etcdDigest="#" cacheDigest="#" diffDetail={"Index":#,"CacheItem":{"Namespace":"default","Name":"ghost","RV":"#"},"EtcdItem":{"Namespace":"default","Name":"keep","RV":"#"}}: noticed: 3 of 3 breaks, 0 of 6 other runs
log E peer_endpoint_lease.go:#] "Unhandled Error" err="unable to update peer endpoint leases: rpc error: code = Unavailable desc = connection error: desc = \"transport: Error while dialing: dial tcp #.#.#.#:#: connect: connection refused\"" logger="UnhandledError": 3 of 3 breaks, 2 of 6 other runs
metric apiserver_request_total{code="500",component="apiserver",dry_run="",group="",resource="configmaps",scope="resource",subresource="",verb="GET",version="v1"}: 1 of 3 breaks, 0 of 6 other runs
  alerts that name it: KubeAPITerminatedRequests
metric apiserver_storage_consistency_checks_total{group="",resource="configmaps",status="failure"}: noticed: 3 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="get",resource="apiServerPeerIPInfo"}: 3 of 3 breaks, 2 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="get",resource="configmaps"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="getCurrentResourceVersion",resource="endpoints"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="getCurrentResourceVersion",resource="limitranges"}: 3 of 3 breaks, 2 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="getCurrentResourceVersion",resource="resourcequotas"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="",operation="getCurrentResourceVersion",resource="services"}: 2 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="admissionregistration.k8s.io",operation="getCurrentResourceVersion",resource="validatingadmissionpolicies"}: noticed: 3 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="apps",operation="getCurrentResourceVersion",resource="deployments"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="certificates.k8s.io",operation="getCurrentResourceVersion",resource="certificatesigningrequests"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="certificates.k8s.io",operation="getCurrentResourceVersion",resource="clustertrustbundles"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="flowcontrol.apiserver.k8s.io",operation="getCurrentResourceVersion",resource="prioritylevelconfigurations"}: 2 of 3 breaks, 1 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="networking.k8s.io",operation="getCurrentResourceVersion",resource="ipaddresses"}: 2 of 3 breaks, 1 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="rbac.authorization.k8s.io",operation="getCurrentResourceVersion",resource="clusterrolebindings"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="resource.k8s.io",operation="getCurrentResourceVersion",resource="deviceclasses"}: 1 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="resource.k8s.io",operation="getCurrentResourceVersion",resource="resourceclaimtemplates"}: 2 of 3 breaks, 1 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="resource.k8s.io",operation="getCurrentResourceVersion",resource="resourceslices"}: 2 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="storage.k8s.io",operation="getCurrentResourceVersion",resource="csinodes"}: 2 of 3 breaks, 0 of 6 other runs
  no default alert names it
metric etcd_request_errors_total{group="storage.k8s.io",operation="getCurrentResourceVersion",resource="storageclasses"}: 2 of 3 breaks, 0 of 6 other runs
  no default alert names it
~~~

## Row 8: A read from cleaned-up history is refused

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 66a8d9d461e0 | linearization (not run: watch, serializable) | yes | yes | yes | no | not healed |
| break 2 | a8e530b70018 | linearization (not run: watch, serializable) | yes | yes | yes | no | not healed |
| break 3 | babc3e7c23d3 | linearization (not run: watch, serializable) | yes | yes | yes | no | not healed |
| twin 1 | 6c1af010c857 | pass | yes | yes | yes | yes | no get or list was wrong |
| twin 2 | 8582705d0e68 | pass | yes | yes | yes | yes | no get or list was wrong |
| twin 3 | b08d7c258f94 | pass | yes | yes | yes | yes | no get or list was wrong |
| clean 1 | 0a6370d6deba | pass | yes | yes | yes | yes | no get or list was wrong |
| clean 2 | c84537122c7e | pass | yes | yes | yes | yes | no get or list was wrong |
| clean 3 | db605d4a90e7 | pass | yes | yes | yes | yes | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the update and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.

## Row 9: A read shows the latest confirmed write

| Run | ID | etcd's checker | 1 | 2 | 3 | 4 | Healing |
|---|---|---|---|---|---|---|---|
| break 1 | 84eb032a71cd | linearization (not run: watch, serializable) | no | yes | yes | not asked | cannot say |
| break 2 | 9f347977e441 | linearization (not run: watch, serializable) | no | yes | yes | not asked | cannot say |
| break 3 | fd3aa053f619 | linearization (not run: watch, serializable) | no | yes | yes | not asked | cannot say |
| twin 1 | a0a8a78bb9de | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 2 | a733c79f9df7 | pass | yes | yes | yes | not asked | no get or list was wrong |
| twin 3 | bf0bf2f2d22d | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 1 | 179e02b377be | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 2 | 34605f874948 | pass | yes | yes | yes | not asked | no get or list was wrong |
| clean 3 | 6d36947444a7 | pass | yes | yes | yes | not asked | no get or list was wrong |

Signals are counters that grew and warning or error lines of the API server's log, between the update and the restart. Only counters named _total or _count are looked at. Gauges are not looked at, because they go up and down in healthy runs. What grew after the last reading of the metrics before the restart is lost. Alerts that read a metric only through a recording rule are not listed.

No signal was in more of the breaks than of the twins and than of the clean runs.
