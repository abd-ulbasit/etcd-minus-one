#!/usr/bin/env bash
# affected-outputs.sh BASE HEAD: for the change from BASE to HEAD, say for each job that a draft may
# skip whether it has to run, as name=true or name=false, for $GITHUB_OUTPUT. It is a script and not
# lines of the workflow so that scripts/affected-test.sh can run it.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
# --no-renames: a moved file counts where it was and where it is.
files=$(git diff --name-only --no-renames "$1...$2")
jobs=$(printf '%s' "$files" | "$here/affected.sh")
printf 'changed:\n%s\njobs:\n%s\n' "$files" "$jobs" >&2
for job in specs baseline mutants rows cluster cluster-scripts; do
  if grep -qx "$job" <<<"$jobs"; then echo "$job=true"; else echo "$job=false"; fi
done
