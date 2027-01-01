# etcd minus one

Kubernetes keeps what it knows in etcd and relies on a set of promises etcd makes. This project asks:
what happens to a cluster when exactly one of those promises is broken? What do people see, does it heal,
and who notices? [The plan](docs/PRD.md) has the details.

**Status: milestone 2 is finished.** All nine promises were broken, three times each, in front of one API server. The results are in [one table](docs/TABLE.md), and [in plain words](docs/milestones/2-runs.md#which-rows-count).
If you want to predict them first, start with [the nine promises](docs/PRD.md#the-nine-promises). Row 1 is told below. A whole cluster, other stores and a write-up are [milestones 3 to 5](docs/PRD.md#milestones). The
whole cluster is being built now. The other two follow after it.

## Row 1: a change that never arrives

A proxy, `minus`, sits between an unmodified API server and an unmodified etcd. When the ConfigMap `ghost` is deleted, `minus` hides that
one change from every watch, the stream in which etcd reports changes. It touches nothing else. Each run has two parts with the same flag:

- **Run A:** no Kubernetes. etcd's own test client sends a few requests through `minus`, and etcd's checker judges what it saw. For the
  break it must name the broken promise, `Reliable`.
- **Run B:** a real API server runs on top. A small client asks it for the objects, once a second at first and then every 10 seconds. Three
  questions are answered: does every answer include all confirmed writes (a delete is a write too), do `get`, `list` and watch agree, did the
  watch see every change once and in order?

| Three runs each, 20 minutes | etcd's checker | Confirmed writes there? | All answers agree? | Every change once, in order? |
|---|---|---|---|---|
| **Break:** the change is hidden | `Reliable` | no | no | no |
| **Twin:** the change is 2 seconds late | pass | yes | yes | yes |
| **Clean:** nothing is touched | pass | yes | yes | yes |

In all three breaks, every `list` showed the deleted object for the whole 20 minutes, while every `get` said that it is gone. It did not heal
by itself. Restarting the API server healed it. The API server noticed: its self-check failed three times in each break, the first time 4 to 7
minutes after the delete, with a log line and a counter, `apiserver_storage_consistency_checks_total`. It repaired nothing, and
no default alert of [kube-prometheus-stack 96.9.4](https://github.com/prometheus-community/helm-charts/releases/tag/kube-prometheus-stack-96.9.4) names that counter.

The **twin** delays the same change by 2 seconds instead of hiding it. That is allowed, so everything must stay right there. `make evidence`
judges the published runs again, see [docs/evidence](docs/evidence/README.md). This is what happened in our
runs, with etcd 3.7.0, Kubernetes 1.37.0 and one API server. It is not a statement about every cluster.

## Try it

You need Go 1.26.12 or newer (Go 1.22 or newer fetches it by itself, unless GOTOOLCHAIN is set to local), make, git, curl and openssl, on an Apple silicon Mac or on Linux (amd64 or arm64). On Linux, `make check` also needs a C
compiler, for the race detector.

```bash
git clone https://github.com/abd-ulbasit/etcd-minus-one && cd etcd-minus-one
make rows-quick ROWS=1 # row 1 in about 5 minutes: break and twin, 2 minutes before the restart. Too short to count.
make rows ROWS=1       # row 1 in about 25 minutes: break, twin and clean, 20 minutes before the restart
make check      # formatting, vet, tests, shellcheck, text rules, and make evidence. About 6 minutes, no cluster.
make evidence   # download the 81 published runs (80 MB, once), judge them again, and compare the table
make baseline   # real kube-apiserver and etcd on localhost, through a proxy that changes nothing
make specs      # check the model. Also needs Java 21 and Node 22, or newer.
make mutants    # change the judge one line at a time: a test must notice. Takes long, CI runs it in parts.
make help       # every target
```

`make rows ROWS=1` makes its three runs side by side. For each it prints what etcd's checker says (run A), the answers to the three questions in
the order of the table (run B), when it healed, and a timeline that counts from the delete. `accepted` in the last lines means that the run
was what it should be, not that Kubernetes did well. The files of each run are in `.lab/rows/rowROW-VARIANT-ID/`, and `.lab/` takes about 0.8 GB.

`ROWS` takes any rows, as in `ROWS="2 5"`. They run side by side too, so more rows take little longer. For rows 2 to 9 the command prints only accepted or
refused, so that you can guess the answers first. The verdict of each run, with the same lines as for row 1, is in
`.lab/rows-verdicts/rowROW-VARIANT-ID.txt`.

**Is it the same as in [the table](docs/TABLE.md)?** Further down that page each row has a section with its breaks, twins and clean runs. Compare
these lines of a verdict with it:

| In the verdict | In the table |
|---|---|
| `etcd's checker says name:` and `checks not run after` | etcd's checker, and `(not run: ...)` |
| `question 1:` and so on, only yes or no | columns 1 to 4. Only row 8 has question 4 |
| the line about healing, without its times | Healing. `no round was wrong` is `no get or list was wrong` there, or `cannot say` if question 1, 2 or 4 is no |

The times differ from run to run. "Who noticed" is not in the verdict of one run. `make rows-quick` restarts the API server after 2 minutes and
cleans up history every 20 seconds instead of every 5 minutes (not for row 9), so compare the answers and how it healed, never the times.

**If a run is refused or fails,** the command ends with an error. This is also what you see when a flag did not do its work.

- **Refused:** the files and the verdict are in the usual places. The reasons are the lines of the verdict that start with `refused:`.
- **Failed:** there is no verdict. The command says which step failed and where its log is. It also shows the end of the log, but not for run B of rows 2 to 9,
  because that could give answers away.

`make check` tests the Go code, and `make baseline` tests the scripts in `lab/`.

In a break of 20 minutes of row 1, this shows when the API server's self-check failed (the times are UTC):

```bash
gzip -dc .lab/rows/row1-break-*/b/apiserver-1.log.gz | grep 'consistency check failed'
```

Everything runs on localhost. The tools downloaded into `.lab/` are pinned and checked by sha256. `make clean` removes them, and your runs too.
`make specs` also installs npm packages into `specs/node_modules`, pinned by the lock file, and downloads the model checker into
`~/.quint`, checked by sha256. `make clean` removes neither. Ports can be changed: see [lab/env.sh](lab/env.sh) and, for the rows,
the top of [lab/rows.sh](lab/rows.sh). On a Mac with Java from Homebrew, first run
`export PATH=/opt/homebrew/opt/openjdk/bin:$PATH`.

`make baseline` compares the kinds of requests Kubernetes made with [contract/requests.txt](contract/requests.txt), then runs etcd's own
checker on a little traffic of its own. `make contract` rewrites that list on purpose.

## Earlier work

- [Mutiny](https://arxiv.org/abs/2404.11169): corrupted and dropped messages between Kubernetes and etcd.
- [etcd robustness tests](https://github.com/etcd-io/etcd/tree/main/tests/robustness): we use their checker as our judge.
- [Kubernetes storage tests](https://github.com/kubernetes/kubernetes/tree/master/test/integration/apiserver/storage): the API server's cache and etcd code against a model, with faults injected inside the test program.
- [KEP-2340](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/2340-Consistent-reads-from-cache) and [KEP-4988](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/4988-snapshottable-api-server-cache): reads from the cache, and its self-check.
- [Sieve](https://github.com/sieve-project/sieve): stale or missing data shown to controllers. [Partial histories](https://sigops.org/s/conferences/hotos/2021/papers/hotos21-s11-sun.pdf), mostly by the same authors, names the three ways in which such a view can be wrong.
- [Kubernetes issue 123072](https://github.com/kubernetes/kubernetes/issues/123072), fixed by [etcd 17555](https://github.com/etcd-io/etcd/pull/17555): an etcd bug that lost watch events in real clusters. Row 1 breaks the same promise.
- [etcd issue 23189](https://github.com/etcd-io/etcd/issues/23189) and [Kubernetes issue 145239](https://github.com/kubernetes/kubernetes/issues/145239): "you are up to date", said too early. Row 4 breaks that promise.
- [etcd's recovery guide](https://etcd.io/docs/v3.6/op-guide/recovery/) and [etcd issue 16028](https://github.com/etcd-io/etcd/issues/16028): what restoring an old copy does to those who watch, and how to avoid it. Row 7 leaves the cure out.
- [Holt](https://arxiv.org/abs/2612.15270): proofs about etcd's own code.
- [f8n](https://github.com/melgenek/f8n), [t4](https://github.com/t4db/t4), [kube-foundationdb](https://github.com/railgrid/kube-foundationdb): other stores that run etcd's robustness tests on themselves.

## Who writes it

All code in this repository is written and reviewed by Claude, an AI model. The owner decides what is built and
can keep a [notebook](docs/NOTEBOOK.md) of explanations. The owner chose to make no predictions.

Licence: [Apache-2.0](LICENSE).
