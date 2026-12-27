# Evidence

## The 81 runs behind the table

Nine runs of each of the nine rows: three breaks, three twins, three clean runs. [One start of the workflow](https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/52022284471) made
them all on 2026-12-26, from commit `f9803e1`. It was the first attempt, and none was refused. This page tells results. To predict them first, open nothing here.

| File | What it is |
|---|---|
| [TABLE.md](../TABLE.md) | What the judge says about all 81, written by `make table`. Nobody edits it |
| [rows.sha256](rows.sha256) | One line for each run: the sha256 of its packed folder, and its name. The packed folders take 80 MB, too much for git. Until they are in a release, the same folders are in the files of the workflow run, which GitHub keeps for 90 days |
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

**The new row 1 against the old one** (next section): the same answers to questions 1 to 3, healed by the restart, and three failed self-checks in each break, the first 4 to 7 minutes after the delete. The new runs were asked more: each answer also had to carry the marks of the confirmed writes, and the copy of a second client had to agree.

## Row 1: no change is skipped

Nine runs of a workflow that ran [row 1 alone](https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/51540401843), on 2026-12-24, all from commit
`bbb417a9`, first attempt. Three hide the delete of `ghost` (break), three deliver it 2 seconds late (twin), three touch nothing (clean).
Each waits 20 minutes before it restarts the API server. Old history was cleaned up every 5 minutes, the default.

| In `row1/` | What it is |
|---|---|
| `table.txt` | What `verdict agree` says about all nine, and who noticed |
| `verdicts.txt` | What `verdict run` says about each: the checker's name, the three answers, the timeline |
| `VARIANT-ID/want.json` | What the run was meant to be, written before it started |
| `VARIANT-ID/a/` | Run A: the log of `minus`, what etcd's client sent and saw, what etcd stored, and the name the checker gave |
| `VARIANT-ID/b/` | Run B: the log of `minus`, every answer the client got, the metrics, the two logs of the API server |

To judge them again, from the root of the repository:

```bash
lab/fetch.sh rules && go build -o .lab/bin/ ./cmd/verdict
.lab/bin/verdict agree -rules .lab/kube-prometheus-stack-* docs/evidence/row1/*-* 2>/dev/null | diff - docs/evidence/row1/table.txt
```

No output means that the answer is the same. `verdict run FOLDER` tells one run in full. For a break, etcd's checker also prints the events that
are missing, as a diff on standard error. That is expected. `verdict agree` wants nine runs of one commit, so it refuses the three of `make rows ROWS=1`.
`make check` does both again for all nine and fails on any difference ([scripts/evidence.sh](../../scripts/evidence.sh)).

**Against the model.** In the [model](../../specs/README.md), once a progress message ("you are up to date") has moved the client past the
dropped change, its copy is wrong until that same object changes again. A reconnect does not help, because it starts from where the
client is. The API server's own copy went wrong too, from the first `list` after the delete until the restart.

One difference: in our runs the later message was the update of `keep`, another object on the same watch. In the model each watch follows
one object, so that case is not in it. The restart healed the copy, because a new API server reads everything again. The model has no
restart, no time and no self-check, so it says nothing about those.

**Against the first measurement** (`drop-delete.txt` below): the same three things. `list` showed the object until the restart, `get` did
not, and the self-check failed three times. Two things differ. The first failed check came about 7 minutes after the delete then, and 4 to
7 minutes now: the check [waits 5 to 7.5 minutes, chosen at random](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/consistency/checker.go).
And `keep` was not updated after the delete then.

**When the self-check failed**, counted from the confirmed delete, from `b/apiserver-1.log`:

| Run | 1st | 2nd | 3rd |
|---|---|---|---|
| `break-0c8762e8073b` | 4m23s | 11m49s | 19m13s |
| `break-e81e62dc5100` | 6m23s | 11m32s | 16m46s |
| `break-ebc1ab40cd74` | 5m21s | 10m39s | 15m39s |

It never failed in the six other runs.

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
