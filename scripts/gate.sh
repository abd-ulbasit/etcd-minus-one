#!/usr/bin/env bash
# gate.sh RESULT...: pass only if every job of the workflow ran and passed. GitHub takes a skipped job for
# a passed one, also a required one, so without this the run of a draft would let it be merged.
# TESTED=true is for a commit of main whose files passed every job in a pull request
# (scripts/tested-tree.sh). Then exactly the jobs that it names may be skipped: four of them.
set -euo pipefail
[ $# -gt 0 ] || { echo "gate.sh: no job results" >&2; exit 1; }
allowed=0 skipped=0
[ "${TESTED:-}" != true ] || allowed=4
for result in "$@"; do
  [ "$result" != skipped ] || [ "$allowed" -eq 0 ] || { skipped=$((skipped + 1)) && continue; }
  [ "$result" = success ] || {
    echo "gate.sh: not every job passed: $*. A draft skips jobs; mark it ready to run them all." >&2
    exit 1
  }
done
[ "$skipped" -eq "$allowed" ] || {
  echo "gate.sh: $skipped jobs were skipped, want $allowed: $*" >&2
  exit 1
}
