# The search for the same work, before milestone 4 is built

Made on 2027-01-01 by Claude, one searcher. The [PRD](../PRD.md#risks-and-when-to-stop) asked for such a search before milestone 2. This one repeats it for the second store.

**The question.** Has somebody already checked, in public, which of etcd's promises kine keeps and which it does not? That means etcd's robustness tests, Jepsen, Porcupine or another checker run on kine with SQLite or Postgres, a table of promises against stores, or a test showing that such a checker finds a certain kine issue.

**The answer.** We found no such table, no run of etcd's checker or of Jepsen on kine with SQLite, MySQL or Postgres, and no checker run that finds [kine issue 861](https://github.com/k3s-io/kine/issues/861). Those are statements about these searches. They do not say that there is none.

Two things close to it do exist. etcd's robustness tests have been run on kine's server with a FoundationDB driver. Kubernetes' own storage tests run on kine with SQLite and Postgres for each pull request.

## The nearest work

| Work | What it did | How it differs from our plan |
|---|---|---|
| [kube-foundationdb, test/robustness](https://github.com/railgrid/kube-foundationdb/tree/main/test/robustness) | Runs a copy of etcd's robustness tests, with Porcupine and the watch checks, on kine with a FoundationDB driver | Another driver. One client. The failpoint does nothing. Revisions without gaps come from a test switch in the driver. The model is changed, because kine keeps no key versions |
| [f8n, tests/api](https://github.com/melgenek/f8n/tree/main/tests/api) | The same kind of run, which its README calls a [subset of etcd's Kubernetes robustness tests](https://github.com/melgenek/f8n#readme). kube-foundationdb says its harness comes from here | As above |
| [t4, robustness tests](https://github.com/t4db/t4/blob/main/website/src/content/docs/testing.md) and Jepsen | Runs etcd's traffic and validators on T4 with kills and network faults. Builds the history from a watch, because there is no etcd log. Also runs Jepsen and compares answers with etcd | Tests T4 itself, not T4 behind kine, and no SQL database. Its way of getting a history is close to our run A |
| [kine's CI](https://github.com/k3s-io/kine/blob/v0.18.0/.github/workflows/pr.yml) with [Kubernetes' storage tests](https://github.com/k3s-io/kine/blob/v0.18.0/scripts/test-run-postgres) | Runs the API server's etcd3 storage tests against kine, with SQLite, Postgres and other backends | Table tests, inside a test program. No history checker, no kill, no verdict per promise |
| [kine's test for issue 861](https://github.com/k3s-io/kine/blob/v0.18.0/pkg/testserver/postgres_test.go) | Forces the timing with one SQL statement, then reads the key back | It proves the bug and the fix with its own assertion. No checker, no run of Kubernetes. We reuse its statement |
| [Kubernetes issue 141652](https://github.com/kubernetes/kubernetes/issues/141652) | Is adding model tests with Porcupine for the API server's storage code | The opening step names etcd and the API server's cache. We saw no plan to run it on kine |
| [canonical/jepsen.dqlite](https://github.com/canonical/jepsen.dqlite) | Jepsen tests for the database dqlite | Tests dqlite's SQL side, not the etcd API of k8s-dqlite. Last push in 2024 |
| [tigerstore](https://github.com/djosh34/tigerstore/issues/5) | A project for another store. Its notes say that no ready-made suite certifies an etcd endpoint | Notes and its own tools. We saw no run on kine |
| [kine issue 676](https://github.com/k3s-io/kine/issues/676), by chenk008, closed | Works out step by step how a list and a watch can miss a change when a row with a lower number is committed later than one with a higher number. It is written about MySQL. [Comments from 2026-07-20 on](https://github.com/k3s-io/kine/issues/676#issuecomment-5021503595) by tboevil report a lost watch event on Postgres, and give another cause: a wait for a missing number that ends after one second | Told from the code, from logs and with a test written for it. kine's maintainer asked for a case with real kine and etcd's client. In our words it is promise 1 |
| [kine-repro](https://github.com/thomastaylor312/kine-repro), [kine pull request 759](https://github.com/k3s-io/kine/pull/759) | Reproduces stalled watches on kine with Postgres under many refused writes | One symptom, not the promises |
| [Jepsen's analyses](https://jepsen.io/analyses) | Have one on etcd 3.4.3 | The index lists none on kine, k3s or dqlite |

Reports about kine that show single promises not kept are in its issues. Examples are [#731](https://github.com/k3s-io/kine/issues/731) (up to date too early), [#825](https://github.com/k3s-io/kine/issues/825) (a conditional write accepted), [#835](https://github.com/k3s-io/kine/issues/835) and [#861](https://github.com/k3s-io/kine/issues/861) (a confirmed create not stored), [#676](https://github.com/k3s-io/kine/issues/676) (a change that a watch never gets) and [#897](https://github.com/k3s-io/kine/issues/897) (a list that leads a client to miss a change, open). Each is about one fault. None of those we read used etcd's checker.

## What the search did not reach

- We ran none of the projects above. What they do comes from their files and pages.
- We did not read the logs of their test runs, so we do not know what passed.
- The forks of kine were listed by name. Their code was not read, apart from what GitHub's code search shows.
- The libraries of IEEE, ACM and USENIX and Google Scholar were not searched themselves. Nor were recordings of talks, the KubeCon schedules, or the Rancher Slack.
- Reddit and Hacker News were reached through web search alone, which showed no thread.
- One query was in Chinese, the others in English.
- On GitHub we read between 8 and 100 results of a query, from the top. Of long threads we read a part.
- GitHub's code search finds little, so nothing found there says little.

## The web

All on 2027-01-01.

- `kine etcd robustness tests run against kine linearizability checker results`
- `Jepsen test k3s kine SQLite Postgres consistency Porcupine etcd-compatible store`
- `Kubernetes 1.38 storage conformance tests etcd-compatible alternative datastores kine KEP`
- (extended) `which etcd guarantees does kine break? comparison table etcd alternatives correctness tested linearizability watch ordering SQLite Postgres blog 2026`
- `kine PostgreSQL watch events missed list missing object k3s late commit revision bug 2026`
- `arXiv 2026 testing etcd-compatible datastores for Kubernetes consistency violations kine dqlite paper`
- `Jepsen dqlite analysis linearizability k8s-dqlite microk8s consistency test results`
- `KubeCon talk kine correctness: is your SQL database a safe etcd replacement, robustness testing`
- (extended) `Testing Kubernetes on non-etcd storage: conformance tests for storage backend guarantees etcd-compatible SIG API Machinery 2026 proposal`
- `kine 用 etcd robustness 测试 SQLite Postgres 线性一致性 watch 事件丢失`
- (extended) `Hacker News OR reddit kine sqlite postgres k3s datastore consistency test found lost events "etcd's robustness" kine`
- `"kine" k3s SQL datastore linearizability violation research paper OR thesis edge Kubernetes consistency evaluation`
- Pages fetched: `github.com/melgenek/f8n` README, `jepsen.io/analyses`, the testing page of `t4db/t4`

## GitHub

All on 2027-01-01.

- Issues and pull requests, `repo:k3s-io/kine` with each of: `robustness`, `porcupine`, `jepsen`, `linearizability`, `linearizable`, `conformance etcd`, `watch missed events`, `missing from list`, `revision backwards`, `progress notify`, `compaction`, `lost write`, `data loss`, `gap fill`, `late commit`, `consistency`
- Lists: all open issues and pull requests of `k3s-io/kine`, its issues created in 2026, its releases, its forks
- Issues: `repo:etcd-io/etcd kine robustness`
- Issues: `repo:etcd-io/etcd robustness test etcd-compatible third party implementation`
- Issues: `repo:etcd-io/etcd robustness without WAL etcd compatible store`
- Issues: `repo:etcd-io/etcd kine`
- Issues: `repo:etcd-io/etcd kine in:comments,body`
- Issues: `repo:etcd-io/etcd etcd-compatible store run robustness tests against`
- Issues: `repo:etcd-io/etcd robustness tests external etcd-compatible server endpoint without WAL`
- Issues: `repo:etcd-io/etcd robustness third-party implementations reuse`
- Issues: `repo:k3s-io/k3s kine jepsen OR porcupine OR linearizability` (the `OR` matched far too much, so this says little)
- Issues: `repo:k3s-io/k3s kine watch events missed`
- Issues: `repo:k3s-io/k3s robustness test kine linearizability`
- Issues: `repo:kubernetes/kubernetes kine watch missing events`
- Issues: `repo:kubernetes/kubernetes kine conformance storage revision etcd-compatible created:>2026-06-01`
- Issues: `repo:kubernetes/kubernetes storage conformance tests third-party etcd-compatible backends created:>2026-01-01`
- Issues: `repo:canonical/k8s-dqlite jepsen OR porcupine OR linearizability OR robustness`
- Issues: `repo:canonical/k8s-dqlite is:issue` with each of: `watch events`, `linearizability`, `missing list`, `revision`
- Issues: `kine etcd robustness tests in:title,body`
- Issues: `porcupine kine etcd`
- Issues: `jepsen kine sqlite etcd in:body created:>2025-01-01`
- Issues: `etcd robustness test against kine`
- Comments of Kubernetes issue 141652, filtered for `kine`, `etcd-compatible`, `third party`, `alternative`
- Discussions: `repo:k3s-io/k3s kine consistency watch`
- Discussions: `kine jepsen OR linearizability OR robustness`
- Repositories: `kine jepsen`
- Repositories: `etcd robustness kine`
- Repositories: `etcd compatibility test suite in:name,description,readme kine`
- Repositories: `etcd conformance in:name,description`
- Repositories: `jepsen k3s in:name,description,readme`
- Repositories: `etcd-compatible robustness porcupine in:readme`
- Repositories: `kine fork robustness test sqlite postgres etcd checker`
- Repositories: `jepsen dqlite`
- Repositories: `rhino etcd in:name,description`
- Code: `"go.etcd.io/etcd/tests/v3/robustness" kine`
- Code: `"robustness/validate" kine sqlite language:go`
- Code: `porcupine kine sqlite language:go`
- Code: `"kine" "porcupine" language:go NOT is:fork`
- Code: `jepsen kine k3s language:clojure`
- Code: `"tests/v3/robustness" kine.sock`
- Code: `"tests/v3/robustness/validate" language:go NOT repo:etcd-io/etcd`

## Copies searched for the words

Cloned on 2027-01-01 and searched for `robustness`, `porcupine`, `jepsen` and related words: `k3s-io/kine`, `melgenek/f8n`, `t4db/t4`, `railgrid/kube-foundationdb`, `canonical/k8s-dqlite`, `nadrama-com/netsy`, `djosh34/tigerstore`, `indyjonesnl/kine-rs`, `avkcode/kine-fdb`, `dyxushuai/pelago`, `jmelis/postgres-controller-backend`, `calfonso/rhino`, `kubewharf/kubebrain`, `xline-kv/Xline`.

## Papers

All on 2027-01-01, arXiv API. Each of these had no result:

- `search_query=all:kine+AND+all:etcd`
- `search_query=all:etcd+AND+all:SQLite+AND+all:Kubernetes`
- `search_query=all:%22etcd-compatible%22`
- `search_query=all:k3s+AND+all:linearizability`
