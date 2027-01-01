# The search for the same work, before milestone 2 is published

Made on 2026-12-26 by Claude: three searchers, one for each part below, and a fourth that checked what they found. The [PRD](../PRD.md#risks-and-when-to-stop) asks for it.

**The question.** Has somebody published a table of etcd's promises against what a Kubernetes cluster does without each one, or runs that break them one at a time?

**The answer.** We found none. That is a statement about these searches. It does not say that there is none.

**The nearest work** is in the PRD, under [What exists already](../PRD.md#what-exists-already). The nearest is [Kubernetes issue 123072](https://github.com/kubernetes/kubernetes/issues/123072): in real clusters etcd lost watch events, and deleted objects stayed in one API server's cache. So what row 1 shows was known.

**What the search did not reach:**

- One thesis, [FReAK](https://www.ideals.illinois.edu/items/131828), injects faults into the control plane of Kubernetes. Its page refused us, so we have read only a summary of its abstract.
- The libraries of IEEE, ACM and USENIX and Google Scholar were not searched themselves. Nor were recordings of talks. One query was in Chinese, the others in English.
- On GitHub only the first 10 to 30 results of a query were read. Of long threads we read a part.
- GitHub's code search finds little, so nothing found there says little.
- The first 30 queries on GitHub were sent as exact phrases by mistake and found nothing. They are marked. Many were asked again in another form.

## The web

- Web: `fault injection between kube-apiserver and etcd proxy break etcd guarantees one at a time what Kubernetes does, who notices`
- Web: `Kubernetes missed watch event from etcd silently dropped, controllers stale cache, apiserver did not notice`
- Web: `what happens to Kubernetes if etcd violates its guarantees: stale reads, lost writes, revision going back after restore, symptoms in cluster`
- Web: `etcd watch duplicate event delivered twice kube-apiserver watch cache symptoms`
- Web: `etcd watch events out of order revision reordered kube-apiserver informer impact`
- Web: `etcd watch progress notify bookmark sent too early, apiserver consistent read from cache returns stale data, events lost`
- Web: `etcd compare-and-swap transaction ignored conflict not detected Kubernetes resourceVersion lost update two controllers`
- Web: `etcd lost acknowledged write Kubernetes object disappeared incident postmortem data loss apiserver`
- Web: `etcd restore from snapshot revision goes back Kubernetes controllers stale watch cache broken "bump revision" blog`
- Web: `etcd compaction error swallowed watch silently resumes "required revision has been compacted" Kubernetes missed deletes`
- Web: `Kubernetes stale read from etcd symptoms duplicate StatefulSet pod two apiservers disagree incident talk`
- Web: `KubeCon talk lying etcd chaos experiment: what if etcd drops, reorders or lies to the API server`
- Web: `SREcon etcd data inconsistency Kubernetes cluster silent divergence nobody alerted apiserver disagree postmortem`
- Web: `gRPC proxy chaos testing etcd API guarantees Kubernetes table "who noticed" metrics logs alerts inconsistency detection experiment blog 2026`
- Web: `replace etcd with a database that weakens guarantees, what breaks in Kubernetes: watch ordering, linearizability requirements list and failure symptoms`
- Web: `Jepsen-style testing of Kubernetes control plane etcd consistency violations effects on controllers study 2025 2026`
- Web: `experiment: injecting faults into etcd responses to see how Kubernetes controllers behave, blog "watch events dropped" "lost writes" "stale reads" results table`
- Web: `kine backend watch events missed or out of order Kubernetes controllers stuck, k3s datastore consistency bug symptoms`
- Web: `running Kubernetes on an eventually consistent or non-linearizable datastore, what goes wrong, engineering blog custom etcd replacement correctness`
- Web: `apiserver_storage_consistency_checks_total mismatch watch cache differs from etcd detection alert blog experiment corrupt`
- Web: `we broke etcd on purpose and watched Kubernetes: rollback, lost events, nothing alerted blog 2026`
- Web: `restored old etcd backup on running cluster what broke: pods orphaned, controllers frozen, kubelet didn't notice, write-up`
- Web: `etcd data inconsistency incident Kubernetes members return different objects, pods reappear, deleted resources come back engineering blog`
- Web: `what does Kubernetes actually require from etcd: each guarantee and what breaks without it, blog`
- Web: `man-in-the-middle proxy between kube-apiserver and etcd to inject bugs: stale, delayed, or forged watch responses, testing tool GitHub`
- Web: `Antithesis OR deterministic simulation testing Kubernetes control plane with faulty etcd: duplicate events, revision rollback, controllers misbehave`
- Web: `"Reasoning about modern datacenter infrastructures using partial histories" HotOS Kubernetes`
- Web: `OpenShift OR Kubernetes bug reproduce "restore" etcd without revision bump informers never see deletes experiment demo blog "resourceVersion" older than cache stuck`
- Web: `Kubernetes told the write succeeded but etcd threw it away, or said conflict did not happen: what would the control plane do, chaos experiment`
- Web: `missed delete event Kubernetes ghost object stays in cache forever until apiserver restart, traced to etcd watch bug, engineering blog`

## GitHub

- GitHub, repositories, sent as an exact phrase: `etcd fault injection proxy`
- GitHub, repositories, sent as an exact phrase: `etcd proxy chaos kubernetes apiserver`
- GitHub, repositories, sent as an exact phrase: `etcd chaos testing proxy`
- GitHub, repositories, sent as an exact phrase: `apiserver etcd fault injection`
- GitHub, repositories, sent as an exact phrase: `etcd gRPC proxy inject stale`
- GitHub, repositories, sent as an exact phrase: `etcd guarantees kubernetes break`
- GitHub, repositories, sent as an exact phrase: `etcd fault injection`
- GitHub, repositories, sent as an exact phrase: `etcd proxy fault`
- GitHub, repositories, sent as an exact phrase: `etcd chaos`
- GitHub, repositories, sent as an exact phrase: `etcd proxy kubernetes`
- GitHub, repositories, sent as an exact phrase: `chaos apiserver etcd`
- GitHub, repositories, sent as an exact phrase: `kube-apiserver fault injection`
- GitHub, repositories, sent as an exact phrase: `etcd robustness`
- GitHub, repositories, sent as an exact phrase: `etcd simulator kubernetes`
- GitHub, repositories, sent as an exact phrase: `etcd shim chaos`
- GitHub, repositories, sent as an exact phrase: `etcd watch drop`
- GitHub, repositories, sent as an exact phrase: `kine etcd`
- GitHub, repositories, sent as an exact phrase: `etcd compatible kubernetes`
- GitHub, issues, sent as an exact phrase: `watch cache inconsistent etcd`
- GitHub, issues, sent as an exact phrase: `watch cache stale etcd restore revision`
- GitHub, issues, sent as an exact phrase: `fault injection etcd proxy apiserver`
- GitHub, issues, sent as an exact phrase: `apiserver data inconsistency dropped watch event`
- GitHub, issues, sent as an exact phrase: `watch cache inconsistency`
- GitHub, issues, sent as an exact phrase: `etcd restore watch cache`
- GitHub, issues, sent as an exact phrase: `stale read apiserver revision etcd`
- GitHub, issues, sent as an exact phrase: `watch dropped event`
- GitHub, issues, sent as an exact phrase: `progress notify watch cache`
- GitHub, issues, sent as an exact phrase: `inconsistency apiserver`
- GitHub, issues, sent as an exact phrase: `fault proxy etcd kube-apiserver`
- GitHub, issues, sent as an exact phrase: `revision went backwards apiserver`
- GitHub, repositories: `etcd fault injection in:name,description,readme`
- GitHub, repositories: `etcd fault proxy in:name,description,readme`
- GitHub, repositories: `etcd chaos in:name,description,readme`
- GitHub, repositories: `etcd proxy kubernetes in:name,description,readme`
- GitHub, repositories: `chaos apiserver etcd in:name,description,readme`
- GitHub, repositories: `apiserver fault injection etcd in:name,description,readme`
- GitHub, repositories: `etcd guarantees kubernetes in:name,description,readme`
- GitHub, repositories: `etcd watch drop events in:name,description,readme`
- GitHub, repositories: `kube-apiserver etcd proxy test in:name,description,readme`
- GitHub, repositories: `etcd stale read proxy in:name,description,readme`
- GitHub, repositories: `break etcd in:name,description,readme`
- GitHub, repositories: `etcd lies apiserver in:name,description,readme`
- GitHub, repositories: `etcd proxy chaos in:name,description`
- GitHub, repositories: `etcd fault in:name,description`
- GitHub, repositories: `etcd chaos in:name,description`
- GitHub, repositories: `etcd proxy inject in:readme kube-apiserver`
- GitHub, repositories: `"watch events" "kube-apiserver" "drop" etcd proxy in:readme`
- GitHub, repositories: `etcd alternative kubernetes in:description`
- GitHub, repositories: `etcd-compatible kubernetes in:description created:>2025-06-01`
- GitHub, repositories: `kubernetes controller staleness testing in:name,description,readme stale watch inject`
- GitHub, repositories: `stale watch cache fault injection controller kubernetes in:readme`
- GitHub, repositories: `etcd conformance kubernetes guarantees in:name,description`
- GitHub, repositories: `etcd API conformance test in:name,description`
- GitHub, repositories: `"between kube-apiserver and etcd" proxy in:name,description,readme`
- GitHub, repositories: `"between the apiserver and etcd" in:name,description,readme`
- GitHub, issues: `repo:kubernetes/kubernetes watch cache inconsistency is:issue created:>2025-12-26`
- GitHub, issues: `repo:kubernetes/kubernetes watch cache etcd restore is:issue created:>2025-12-26`
- GitHub, issues: `repo:kubernetes/kubernetes stale etcd revision apiserver is:issue created:>2025-12-26`
- GitHub, issues: `repo:etcd-io/etcd kubernetes watch dropped event is:issue created:>2025-12-26`
- GitHub, issues: `repo:etcd-io/etcd kubernetes progress notify watch cache created:>2025-12-26`
- GitHub, issues: `repo:etcd-io/etcd kubernetes inconsistency is:issue created:>2025-12-26`
- GitHub, issues: `etcd proxy fault kube-apiserver created:>2025-12-26`
- GitHub, issues: `apiserver etcd revision went backwards created:>2025-12-26`
- GitHub, issues: `repo:k3s-io/kine watch events missed controller created:>2025-12-26`
- GitHub, issues: `repo:k3s-io/kine progress revision stale created:>2025-12-26`
- GitHub, issues: `repo:k3s-io/kine missed watch events pods stuck`
- GitHub, issues: `repo:kubernetes/kubernetes etcd restore revision watch cache stale controllers is:issue`
- GitHub, issues: `repo:kubernetes/kubernetes progress notify bookmark etcd missed events created:>2025-12-26`
- GitHub, issues: `repo:kubernetes/kubernetes ConsistentListFromCache missing objects created:>2025-12-26`
- GitHub, issues: `repo:etcd-io/etcd watch lost events kubernetes revision restore created:>2025-12-26 is:issue`
- GitHub, issues: `repo:kubernetes/kubernetes compaction watch cache etcd 'required revision has been compacted' created:>2025-12-26 is:issue`
- GitHub, issues: `kine kubernetes guarantee linearizable 'watch' missing limitation controller stuck created:>2025-12-26`
- GitHub, issues: `repo:kubernetes-sigs/kwok etcd fault`
- GitHub, issues: `repo:chaos-mesh/chaos-mesh etcd response watch`
- GitHub, issues: `repo:etcd-io/etcd robustness kubernetes watch guarantee broken created:>2025-12-26`
- GitHub, issues: `repo:etcd-io/etcd label:type/bug watch events lost created:>2025-12-26`
- GitHub, issues: `repo:kubernetes/kubernetes watchcache missing events etcd created:>2025-12-26 is:issue`
- GitHub, issues: `repo:kubernetes/kubernetes etcd data inconsistency apiserver serves stale created:>2025-12-26 is:issue`
- GitHub, issues: `repo:etcd-io/etcd bump-revision restore kubernetes informer cache`
- GitHub, issues: `repo:kubernetes/kubernetes etcd restored from snapshot controllers stale informers is:issue`
- GitHub, issues: `repo:kubernetes/kubernetes fault injection proxy etcd watch test is:pr created:>2025-12-26`
- GitHub, issues: `org:etcd-io gRPC proxy drop watch response kubernetes apiserver test created:>2025-12-26`
- GitHub, discussions: `etcd watch cache inconsistency kubernetes proxy fault`
- GitHub, discussions: `repo:etcd-io/etcd kubernetes inconsistency`
- GitHub, discussions: `repo:k3s-io/kine guarantee`
- GitHub, code: `"etcdserverpb.WatchResponse" drop event fault inject apiserver language:go -repo:etcd-io/etcd`
- GitHub, code: `"drop-watch-event" etcd`
- GitHub, code: `etcdserverpb RegisterWatchServer chaos kube-apiserver proxy`
- GitHub, code: `"CompactRevision" "fault" "etcd-servers" proxy inject language:go`
- GitHub, code: `"--etcd-servers" "fault proxy" watch event drop`
- GitHub, code: `"stale read" "etcd proxy" apiserver inject language:go`
- GitHub, code: `WatchResponse Events drop chaos apiserver etcd proxy language:go NOT is:fork`
- GitHub, code: `"etcd-fault-proxy"`
- GitHub, code: `"etcdchaos" apiserver watch`
- GitHub, code: `"stale reads" "kube-apiserver" "etcd proxy" fault language:markdown`
- GitHub, code: `"proxy between kube-apiserver and etcd" fault`
- GitHub, code: `"between kube-apiserver and etcd" inject drop language:go`

## Papers

- Web: `fault injection etcd guarantees Kubernetes control plane behavior watch events lost reordered study paper`
- Web: `arXiv 2025 Kubernetes control plane data store consistency violation controllers effect empirical study`
- Web: `papers citing "Mutiny" How Fault-Tolerant is the Kubernetes Cluster Orchestration System fault injection etcd 2025 2026`
- Web: `Sieve partial histories cluster controllers follow-up 2025 2026 testing stale state watch cache Kubernetes OSDI SOSP`
- Web: `master thesis etcd consistency violation Kubernetes fault injection proxy between kube-apiserver and etcd`
- Web: `"etcd" "stale reads" OR "lost writes" impact on Kubernetes controllers experimental evaluation arXiv 2024`
- Web: `Reasoning about modern datacenter infrastructures using partial histories HotOS Kubernetes staleness time traveling`
- Web: `replacing etcd in Kubernetes with weaker consistency database effect on controllers paper eventual consistency apiserver storage VLDB SIGMOD`
- Web: `restoring etcd snapshot Kubernetes controllers inconsistency revision goes back in time research paper 2023 2024 2025`
- Web: `which storage guarantees does a cluster orchestrator need: minimal consistency requirements Kubernetes state store formal analysis arXiv 2026`
- Web: `Acto operator testing citing work 2025 2026 control plane fault injection state store Kubernetes silent failures detection metrics alerts`
- Web: `site:arxiv.org Kubernetes watch cache consistency violation informer missed events fault injection 2026`
- Web: `Kubernetes on distributed SQL or alternative datastore (kine, dqlite) consistency anomalies impact on controllers thesis`
- Web: `bachelor OR master thesis chaos engineering etcd data inconsistency Kubernetes detection metrics alerts diva-portal OR aaltodoc OR tum`
- Web: `"Kubernetes" "linearizability" violation storage backend experiment duplicate pods stale apiserver empirical paper IEEE ISSRE DSN 2025 2026`
- Web: `Network partitions and etcd failures effect on Kubernetes orchestration reliability experimental study IEEE 2023 2024`
- Web: `silent data inconsistency in etcd Kubernetes "nobody noticed" corruption detection study USENIX ATC FAST 2025 2026 metadata store faults orchestrator`
- Web: `verification of Kubernetes controllers assumptions about etcd and API server watch guarantees Anvil Kivi model checking violated assumption consequences`
- Web: `fault injection dropping delaying reordering kube-apiserver watch notifications to find failures, research 2026 arXiv controllers "watch events"`
- Web: `"Mutiny" Kubernetes follow-up Barletta Cotroneo 2025 2026 control plane resilience orchestration state corruption new paper`
- Web: `Garen: Reliable Cluster Management with Atomic State Reconciliation EuroSys 2026 stale state Kubernetes`
- Web: `Arsc Automated Reconciliation for State Correctness of Cluster Management ICDCS 2025`
- Web: `FReAK: fault injection based resilience assessment of Kubernetes, Illinois master's thesis 2024 abstract`
- Web: `table of etcd consistency guarantee violations and resulting Kubernetes symptoms detection: lost write, stale read, watch gap, compaction, restore, research study 2026`
- arXiv API: `search_query=all:etcd&sortBy=submittedDate&sortOrder=descending&max_results=100`
- arXiv API: `search_query=all:%22kube-apiserver%22`
- arXiv API: `search_query=all:Kubernetes+AND+all:etcd`
- arXiv API: `search_query=all:Kubernetes+AND+all:%22fault+injection%22`
- arXiv API: `search_query=all:Kubernetes+AND+all:%22stale%22`
- Semantic Scholar, who cites: `arXiv:2404.11169/citations (Mutiny)`
- Semantic Scholar, who cites: `citations of 'Automatic Reliability Testing for Cluster Management Controllers' (Sieve)`
- Semantic Scholar, who cites: `citations of 'Acto Automatic End-to-End Testing for Operation Correctness of Cloud System Management'`

## The checker

- Web: `FReAK fault injection resilience assessment of Kubernetes thesis (name of its author) etcd corrupt message fault types control plane failure modes`
- Web: `"White-Box Fault Analysis for Kubernetes-Style Control Plane Semantics" watch event loss MVCC conflict`
- Web: `Kubernetes on kine Postgres or MySQL asynchronous replica failover lost recent writes revision went back controllers stuck what happened to cluster`
- Web: `etcd unsafe-no-fsync OR lying disk power loss lost acknowledged writes Kubernetes cluster experiment what happens to pods and controllers afterwards`
- Web: `kube-apiserver etcd watch 事件丢失 乱序 故障注入 实验 watch cache 与 etcd 数据不一致 现象 告警`
- Web: `TLA+ OR P OR Quint model of Kubernetes API server and etcd: remove one etcd guarantee, counterexample, controllers see stale or missing objects`
- Web: `KubeCon talk demo etcd snapshot restore time travel live cluster controllers kubelet keep old revisions pods orphaned "resourceVersion" results we tested`
- GitHub, repositories: `jepsen kubernetes in:name,description`
- GitHub, repositories: `etcd corruption kubernetes in:name,description`
- GitHub, repositories: `kubernetes control plane fault injection etcd in:description created:>2025-06-01`
- GitHub, code: `"etcdchaos" apiserver watch`
- GitHub, code: `repo:openshift/hypershift etcdchaos`
