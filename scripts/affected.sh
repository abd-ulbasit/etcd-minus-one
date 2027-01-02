#!/usr/bin/env bash
# Which CI jobs do these changed files affect? Reads file names, one to a line, from standard input and
# prints the jobs, one to a line. Only the run of a draft pull request asks, to save minutes; everything
# else runs every job. A rule that says too little would skip a check without a sound, so a path that no
# rule knows runs everything, and so does an empty list.
set -euo pipefail

specs='' baseline='' mutants='' rows='' cluster='' cluster_scripts='' files=0
everything() { specs=1 baseline=1 mutants=1 rows=1 cluster=1 cluster_scripts=1; }
unknown() {
  echo "affected.sh: no rule for $1" >&2
  everything
}

while IFS= read -r path || [ -n "$path" ]; do
  files=$((files + 1))
  # The first pattern that matches counts, and * also matches a slash.
  case $path in
    Makefile | .github/workflows/check.yml) everything ;;
    go.mod | go.sum | internal/*) baseline=1 mutants=1 rows=1 ;;
    cmd/* | lab/*) baseline=1 rows=1 ;;
    contract/*) baseline=1 ;;
    specs/*) specs=1 ;;
    scripts/mutants*) mutants=1 ;;
    # No job of check.yml uses these beyond make check, which tests them.
    .github/workflows/rows.yml | scripts/short-runs* | scripts/agree-rows* | scripts/held* | scripts/scrub*) ;;
    .github/workflows/cluster.yml | scripts/agree-cluster.sh | scripts/cluster-job-test.sh | scripts/cluster-job-workflow.yml) ;;
    scripts/cluster-job.sh) ;; # only the jobs of a cluster run it: see below
    docs/*) ;;
    */*) unknown "$path" ;;
    *.md | LICENSE) ;;
    *) unknown "$path" ;;
  esac
  # The short runs in a cluster: what such a run is made of, judged by or asked about. A new package
  # counts until it is named here. The packages of the judge are here until issue 133: after that
  # "make check" judges real runs again.
  case $path in
    # For tests, other stores, one API server alone, and the table of runs that are there.
    internal/fakeetcd/* | internal/kinds/* | internal/replay/* | internal/table/* | cmd/observe/*) ;;
    internal/* | cmd/* | lab/cluster/* | go.mod | go.sum | scripts/cluster-job.sh) cluster=1 ;;
    # run.sh of a cluster calls these, for run A, the downloads and the folder of a run.
    lab/run.sh | lab/env.sh | lab/fetch.sh | lab/etcd.sh | lab/collect.sh | lab/search.sh) cluster=1 ;;
  esac
  # The whole of lab/test-cluster.sh, which makes real clusters.
  case $path in
    lab/cluster/* | lab/test-cluster*.sh | lab/env.sh) cluster_scripts=1 ;;
  esac
done
[ "$files" -gt 0 ] || everything

# make check is cheap and looks at every text file, so it always runs.
echo check
[ -z "$specs" ] || echo specs
[ -z "$baseline" ] || echo baseline
[ -z "$mutants" ] || echo mutants
[ -z "$rows" ] || echo rows
[ -z "$cluster" ] || echo cluster
[ -z "$cluster_scripts" ] || echo cluster-scripts
