# Evidence

## The 81 runs behind the table

Nine runs of each of the nine rows: three breaks, three twins, three clean runs. [One start of the workflow](https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/52022284471) made
them all on 2026-12-26, from commit `f9803e1`. It was the first attempt, and none was refused. This page tells results. To predict them first, open nothing here.

| File | What it is |
|---|---|
| [TABLE.md](../TABLE.md) | What the judge says about all 81, written by `make table`. Nobody edits it |
| [rows.sha256](rows.sha256) | One line for each run: the sha256 of its packed folder, and its name. The packed folders take 80 MB, too much for git. They are in a [release](https://github.com/abd-ulbasit/etcd-minus-one/releases/tag/rows) |
| [Which rows count](../milestones/2-runs.md#which-rows-count) | What a user would notice in each row, in plain words, and the stop rule |

In each folder: `want.json` says what the run was meant to be. `a/` is run A, with the log of `minus`, what etcd's client sent and saw, and what its checker said.
`b/` is run B, with the log of `minus`, every answer the client got, the metrics, and the two logs of the API server.

**When the self-check failed**, counted from the last confirmed change of `ghost`, from `b/apiserver-1.log.gz`. In rows 1, 2 and 7 it failed three times in every break. In the 54 twins and clean runs it never failed, and neither did it in the breaks of the other rows.

| Row | Break 1 | Break 2 | Break 3 |
|---|---|---|---|
| 1 | 5m54s, 11m17s, 17m27s | 6m20s, 13m41s, 19m41s | 4m42s, 10m27s, 17m51s |
| 2 | 5m21s, 10m56s, 16m36s | 5m32s, 11m50s, 18m13s | 6m29s, 12m59s, 19m15s |
| 7 | 4m19s, 10m41s, 16m00s | 6m05s, 13m31s, 19m51s | 4m23s, 9m50s, 17m10s |

**One signal in the table that means little.** For row 7 the table also names `etcd_request_errors_total`. It grew for one kind of object in all three breaks and in no other run, so it meets the rule. But etcd is stopped
twice in the twins of that row too, for about 8 seconds each time, and there the same counter names 10 to 23 combinations of object and request. It shows that etcd was away, not that it came back with an older copy.

**Two cells under "Healing" that need a word.** Row 4: "healed by the restart" is about the copy of the second client. Every `get` and `list` was right again about 2 seconds after the create. Row 9: "cannot say" means that an answer was wrong, but in none of the rounds that the judge counts. The one wrong `get` came before them, and every later `get` and `list` was right.

**Judged again.** `make evidence`, a part of `make check`, downloads the 81 packed folders from the [release](https://github.com/abd-ulbasit/etcd-minus-one/releases/tag/rows), compares each with its sum, judges them all, and fails
if one character of the table differs ([lab/evidence.sh](../../lab/evidence.sh)). To see one run in full, unpack its file from `.lab/evidence-release/` and use `go run ./cmd/verdict run -o FILE FOLDER`. FILE must be new.
For a break, etcd's checker also prints the events that are missing, on standard error. That is expected.

## Row 1 against the model and earlier runs

**Against the model.** In the [model](../../specs/README.md), once a progress message ("you are up to date") has moved the client past the
dropped change, its copy is wrong until that same object changes again. A reconnect does not help, because it starts from where the
client is. The API server's own copy went wrong too, from the first `list` after the delete until the restart.

One difference: in our runs the later message was the update of `keep`, another object on the same watch. In the model each watch follows
one object, so that case is not in it. The restart healed the copy, because a new API server reads everything again. The model has no
restart, no time and no self-check, so it says nothing about those.

**Against the nine runs of milestone 1.** They were made on 2026-12-24 from commit `bbb417a9`, and were in this folder until the 81 runs took their place. They are still in the
[history of this repository](https://github.com/abd-ulbasit/etcd-minus-one/tree/b299e7f/docs/evidence/row1). Both say the same: the same answers to questions 1 to 3, healed by the restart, and three failed self-checks in each break, the first 4 to 7 minutes after the delete.
The new runs were asked more: each answer also had to carry the marks of the confirmed writes, and the copy of a second client had to agree.

**Against the first measurement** (`drop-delete.txt` below): the same three things. `list` showed the object until the restart, `get` did
not, and the self-check failed three times. Two things differ. The first failed check came about 7 minutes after the delete then, and 4 to
7 minutes now: the check [waits 5 to 7.5 minutes, chosen at random](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/consistency/checker.go).
And `keep` was not updated after the delete then.

## Early measurements, 2026-12-23

Raw output behind the numbers in the [PRD](../PRD.md), from throwaway code.

The last two rows of this list show what happens in rows 2 to 5 and 7.

| File | What it is |
|---|---|
| `drop-delete.txt` | Row 1: one hidden delete, watched for 26 minutes, then an API server restart |
| `clean.txt` | The same run with nothing hidden |
| `check-run1.txt`, `check-run2.txt` | What etcd's checker said about each break, two runs |
| `kube-run1.txt`, `kube-run2.txt`, `heal.txt` | What Kubernetes showed for each break, two runs |

In the `kube` and `heal` runs old history was cleaned up every 20 seconds instead of every 5 minutes, so some effects show
up much sooner than they would on a normal API server. A separate review session repeated the check runs and five of the Kubernetes
runs with the same outcome.

These files also contain a lease (time limit) experiment. The PRD explains why that promise was left out.
