#!/usr/bin/env bash
# cluster-job.sh ROW VARIANT...: one job of cluster.yml or check.yml. It makes these runs of the row side
# by side (lab/cluster/run.sh), samples what the machine has left, and asks cmd/fits about it, which is
# called here and nowhere else. It ends with 0 only if every run was accepted and the job fits. It
# tells GITHUB_OUTPUT fits=true or fits=false, and what it writes of its own is in RUNNER_TEMP.
#
# The log is public, so of what run.sh prints only the times and the steps that failed get into it. It
# exists so that both workflows do this in the same way. If it were wrong, an answer could be printed,
# or runs of a machine that was too full could become evidence.
set -euo pipefail
[ $# -ge 2 ] || { echo "usage: scripts/cluster-job.sh ROW VARIANT..." >&2; exit 2; }
cd "$(dirname "$0")/.."
row=$1
shift
pairs=()
for variant in "$@"; do pairs+=("$row:$variant"); done
tmp=${RUNNER_TEMP:?}
meminfo=${MEMINFO:-/proc/meminfo} # the variable is for scripts/cluster-job-test.sh

# sample: one line, the free memory and the free disk in KiB, the less of / and here.
sample() {
  echo "$(awk '/^MemAvailable:/ { print $2 }' "$meminfo")" \
    "$(df -Pk / . | awk 'NR > 1 { print $4 }' | sort -n | head -n 1)"
}
sample >"$tmp/machine"
(while sleep 10; do sample; done) >>"$tmp/machine" &
sampler=$!
trap 'kill "$sampler" 2>/dev/null || true' EXIT

# Go marks a build as modified when the checkout has a file that Git does not know, and "verdict
# agree" refuses the runs of such a build. run.sh builds first thing.
changed=$(git status --porcelain)
[ -z "$changed" ] || { printf 'cluster-job.sh: the checkout is not clean before the build:\n%s\n' "$changed" >&2; exit 2; }

status=0
lab/cluster/run.sh "${pairs[@]}" >"$tmp/run.log" 2>&1 || status=$?

shown='^(machine: |runs \(|A quick run|These programs carry no clean commit|lab/cluster/run\.sh: )'
shown="$shown|^row[1457]-[a-z]+: (.* started$|.* done in [0-9]+s$|failed: |stopped by a signal|the .* may be left)"
grep -E "$shown" "$tmp/run.log" || echo "cluster-job.sh: run.sh printed no line that may be shown"
# The end of a step's log, for the steps that say nothing about what a run showed. Run A, the steps of
# the row and the judging do. Of a folder that collect.sh refused this gives the reason.
for variant in "$@"; do
  for step in the-cluster asking-the-versions the-alerts stopping-the-alerts the-end-of-the-run \
    taking-the-cluster-down collecting; do
    grep -qxF "row$row-$variant: failed: ${step//-/ }" "$tmp/run.log" || continue
    echo "row$row-$variant, the end of the log of $step:"
    tail -n 15 .lab/cluster-raw/"row$row-$variant-"*.logs/"$step.log"
  done
done

# The logs of run A, the steps of the row and the judging can hold answers, so they are never shown. The
# log of such a step that failed goes into a folder of its own for the workflow to upload, if the search
# of lab/collect.sh finds nothing in it that may not be published.
fail() { echo "cluster-job.sh: $1" >&2; exit 2; }
# shellcheck source=lab/search.sh
source lab/search.sh
# keep_log VARIANT STEP
keep_log() (
  logs=(.lab/cluster-raw/"row$row-$1-"*.logs)
  log=${logs[0]}/$2.log want=${logs[0]%.logs}/want.json net=""
  [ -f "$log" ] || { echo "row$row-$1: the log of $2 is not there"; return; }
  [ ! -f "$want" ] || net=$(field "$want" network '[0-9./]*')
  # Without a cluster the run has no network of its own: then only what every run may have.
  search_as_cluster "$net" || search_as_cluster 10.96.0.0/16
  found=0
  said=$(search "$log" "$2.log") || found=$?
  if [ "$found" -ne 0 ]; then
    printf 'row%s-%s: the log of %s is not uploaded:\n%s\n' "$row" "$1" "$2" "$said"
    return
  fi
  mkdir -p "$tmp/step-logs/$1" && cp "$log" "$tmp/step-logs/$1/"
  echo "row$row-$1: the log of $2 goes into a folder for the upload"
)
for variant in "$@"; do
  for step in run-A the-steps-of-the-row judging; do
    ! grep -qxF "row$row-$variant: failed: ${step//-/ }" "$tmp/run.log" || keep_log "$variant" "$step"
  done
done
[ "$status" -eq 0 ] || echo "cluster-job.sh: run.sh ended with $status: a run failed or was not taken"
# A sampler that stopped may have missed the lowest sample, as when the machine ran out of memory.
sampled=1
kill "$sampler" 2>/dev/null || sampled=0
[ "$sampled" -eq 1 ] || echo "cluster-job.sh: the sampler of the machine stopped before the end"

go build -o "$tmp/fits" ./cmd/fits || exit 2
fits=0
"$tmp/fits" -log "$tmp/run.log" -machine "$tmp/machine" -runs .lab/cluster-runs "${pairs[@]}" || fits=$?
# What was measured and not kept stays "does not fit". Without that, missing samples are missing like
# any other number.
[ "$fits" -ne 0 ] || [ "$sampled" -eq 1 ] || fits=2
if [ "$fits" -eq 0 ]; then echo fits=true; else echo fits=false; fi >>"${GITHUB_OUTPUT:?}"
# Both answers are red. The code and the line say which, as people do different things after each.
case $fits in
0) [ "$status" -eq 0 ] || exit 2 ;;
1) echo "::error::does not fit: a limit was measured and not kept. Write it down with its reason: docs/milestones/3-runs.md." ;;
*) echo "::error::cannot tell: something is missing. Somebody looks first, before anything is made again." ;;
esac
exit "$fits"
