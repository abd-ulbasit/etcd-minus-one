#!/usr/bin/env bash
# Record the requests Kubernetes makes and compare them with contract/requests.txt, then run etcd's checker.
# Usage: lab/baseline.sh          compare
#        lab/baseline.sh write    rewrite contract/requests.txt on purpose
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
want=$ROOT/contract/requests.txt
kinds=$LAB/$RUN_NAME-requests.txt # outside the run folder, which the second run deletes

# The second half runs inside lab/run.sh, while the servers are still up.
if [ "${1:-}" = reduce ]; then
  "$ROOT/lab/workload.sh"
  LC_ALL=C sort -u "$RUN/requests.log" >"$kinds"
  exit 0
fi
[[ ${1:-} == "" || ${1:-} == write ]] || { echo "usage: lab/baseline.sh [write]" >&2; exit 2; }

(cd "$ROOT" && go build -o "$LAB/judge" ./cmd/judge)

# The baseline is about a proxy that changes nothing: nothing left in the shell may add a flag to it.
unset MINUS_FLAGS RUN_ID
# A short compaction interval, so that compaction requests show up within one run.
COMPACTION=5s "$ROOT/lab/run.sh" all "$ROOT/lab/baseline.sh" reduce
if [ "${1:-}" = write ]; then
  cp "$kinds" "$want"
  echo "wrote contract/requests.txt"
else
  diff -u "$want" "$kinds" || { echo "the request list differs from contract/requests.txt" >&2; exit 1; }
  echo "request list matches contract/requests.txt ($(wc -l <"$want" | tr -d ' ') kinds)"
fi

# etcd's checker needs a store that starts empty, so it gets a fresh one with no API server.
"$ROOT/lab/run.sh" etcd "$LAB/judge" -endpoint "127.0.0.1:$MINUS_PORT" -data-dir "$RUN/etcd-data"
