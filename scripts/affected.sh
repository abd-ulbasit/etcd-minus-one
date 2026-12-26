#!/usr/bin/env bash
# Which CI jobs do these changed files affect? Reads file names, one to a line, from standard input and
# prints the jobs, one to a line. Only the run of a draft pull request asks, to save minutes; everything
# else runs every job. A rule that says too little would skip a check without a sound, so a path that no
# rule knows runs everything, and so does an empty list.
set -euo pipefail

specs='' baseline='' mutants='' rows='' files=0
everything() { specs=1 baseline=1 mutants=1 rows=1; }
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
    .github/workflows/rows.yml | scripts/short-runs* | scripts/agree-rows* | scripts/held* | scripts/scrub* | scripts/evidence*) ;;
    docs/*) ;;
    */*) unknown "$path" ;;
    *.md | LICENSE) ;;
    *) unknown "$path" ;;
  esac
done
[ "$files" -gt 0 ] || everything

# make check is cheap and looks at every text file, so it always runs.
echo check
[ -z "$specs" ] || echo specs
[ -z "$baseline" ] || echo baseline
[ -z "$mutants" ] || echo mutants
[ -z "$rows" ] || echo rows
