#!/usr/bin/env bash
# gate.sh RESULT...: pass only if every job of the workflow ran and passed. GitHub takes a skipped job for
# a passed one, also a required one, so without this the run of a draft would let it be merged.
set -euo pipefail
[ $# -gt 0 ] || { echo "gate.sh: no job results" >&2; exit 1; }
for result in "$@"; do
  [ "$result" = success ] || {
    echo "gate.sh: not every job passed: $*. A draft skips jobs; mark it ready to run them all." >&2
    exit 1
  }
done
