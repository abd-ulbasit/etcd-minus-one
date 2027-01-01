Cut from the files of three real runs of row 4 in a cluster (`break`, `twin`, `clean`), for `real_test.go`.

- `minus.jsonl`: the run line, every line of each put or delete of a Pod, ConfigMap, StatefulSet or Deployment in
  `default` that began up to 0.1 s after our create of `ghost` was answered, and of the watch that got `ghost` only its
  open line and the message with `ghost`. Lines are as `minus` wrote them. Only the end line counts anew.
- `audit.jsonl`: the requests of those writes, one pod watch from before `keep`, and the start of the node's first watch
  of `ghost`. Only the fields that `internal/record` reads are left. Of an answer, only name, version, UID and deletion time.
- `cluster.jsonl`: the run line, our three requests and an end line.

The runs were made before our client wrote the ConfigMap `end` as its last write. `real_test.go` adds that write to
all three logs. The run lines name commit `c4ea0d9`, which is on no branch.

Nothing after that 0.1 s is kept but the message with `ghost`, and no round, so these files do not show how a run ended.
