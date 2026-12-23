# Early measurements, 2026-12-23

Raw output behind the numbers in the [PRD](../PRD.md), from throwaway code.

**Owner: do not open the last two rows yet.** They show what happens in rows 2 to 5 and 7. Write your predictions in
[the notebook](../NOTEBOOK.md) first.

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
