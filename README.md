# etcd minus one

Kubernetes keeps what it knows in etcd and relies on a set of promises etcd makes. This project asks:
what happens to a cluster when exactly one of those promises is broken? What do people see, does it heal,
and who notices? [The plan](docs/PRD.md) has the details.

**Status: being built, nothing to use yet.**

## What works today

The test bed only. Nothing breaks a promise yet. You need Go, make, git, curl and openssl, on an Apple silicon
Mac or on Linux (amd64 or arm64). On Linux, `make check` also needs a C compiler, for the race detector. The tools downloaded into `.lab/` are pinned and checked by sha256.

`make specs` also installs npm packages into `specs/node_modules`, pinned by the lock file, and downloads the
model checker into `~/.quint`, checked by sha256. `make clean` removes neither.

```bash
make check      # formatting, vet, tests, shellcheck, text rules. No cluster.
make baseline   # real kube-apiserver and etcd on localhost, through a proxy that changes nothing
make specs      # check the model. Also needs Java 21 and Node 22, or newer.
make help       # every target
```

`make baseline` compares the kinds of requests Kubernetes made with
[contract/requests.txt](contract/requests.txt), then runs etcd's own checker on a little traffic of its own.
`make contract` rewrites that list on purpose. Ports can be changed: see [lab/env.sh](lab/env.sh).

On a Mac with Java from Homebrew, first run `export PATH=/opt/homebrew/opt/openjdk/bin:$PATH`.

## Earlier work

- [Mutiny](https://arxiv.org/abs/2404.11169): corrupted and dropped messages between Kubernetes and etcd.
- [etcd robustness tests](https://github.com/etcd-io/etcd/tree/main/tests/robustness): we use their checker as our judge.
- [Kubernetes storage tests](https://github.com/kubernetes/kubernetes/tree/master/test/integration/apiserver/storage): the API server's cache and etcd code against a model, with faults injected inside the test program.
- [KEP-2340](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/2340-Consistent-reads-from-cache) and [KEP-4988](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/4988-snapshottable-api-server-cache): reads from the cache, and its self-check.
- [Sieve](https://github.com/sieve-project/sieve): stale or missing data shown to controllers.
- [Holt](https://arxiv.org/abs/2612.15270): proofs about etcd's own code.
- [f8n](https://github.com/melgenek/f8n), [t4](https://github.com/t4db/t4), [kube-foundationdb](https://github.com/railgrid/kube-foundationdb): other stores that run etcd's robustness tests on themselves.

## Who writes it

All code in this repository is written and reviewed by Claude, an AI model. The owner decides what is built and
keeps a notebook of predictions and explanations.

Licence: [Apache-2.0](LICENSE).

