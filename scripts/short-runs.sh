#!/usr/bin/env bash
# short-runs.sh DIR... <OUTPUT: read what "verdict agree" printed for nine short runs, and pass only
# if it refused them for being short and for nothing else. A pull request that changes the workflow
# of the evidence runs makes nine runs of 2 minutes, which can never count. What they can show is
# that everything else about them is right.
#
# If it were wrong, the workflow could be merged with a fault in it that only the nine long runs
# would show. So every line must be one that is expected here: a line this script does not know
# fails it. The words are those of internal/agree.
set -euo pipefail

fail() { echo "short-runs.sh: $1" >&2 && exit 1; }
[ $# -eq 9 ] || fail "want 9 folders, got $#"

# The two things a run of 2 minutes cannot have: 20 minutes before the restart, and two clean-ups
# of the history, which come 5 minutes apart. A run of 2 minutes waits 2 minutes and sees no
# clean-up at all. Another length or a clean-up is a fault in the lab, not shortness.
length='^2m[0-9]+(\.[0-9]+)?s between the delete and the restart, want 20m0s or more$'
cleanups='^no two history clean-ups about 5 minutes apart between the delete and the restart: 0 successful Compact calls there$'

dirs=("$@")
judged=() long=() cleaned=() unexpected=0

# take LINE: note what the line says about which folder, or that it says something else.
take() {
  local line=$1 rest=${1#refused: } i tail
  for i in "${!dirs[@]}"; do
    [[ $rest == "${dirs[i]}: "* ]] || continue
    tail=${rest#"${dirs[i]}: "}
    if [ "$line" = "$rest" ]; then
      if [[ $tail =~ ^(break|twin|clean),\ name\  ]]; then judged[i]=1 && return; fi
    elif [[ $tail =~ $length ]]; then
      long[i]=1 && return
    elif [[ $tail =~ $cleanups ]]; then
      cleaned[i]=1 && return
    fi
  done
  echo "short-runs.sh: not a reason of shortness: $line" >&2
  unexpected=1
}

lines=0
while IFS= read -r line || [ -n "$line" ]; do
  lines=$((lines + 1))
  take "$line"
done
[ "$lines" -gt 0 ] || fail "no output from verdict agree"

# A folder without both reasons was not measured, or agree accepted it.
for i in "${!dirs[@]}"; do
  [ -n "${judged[i]:-}" ] || fail "${dirs[i]} was not judged"
  [ -n "${long[i]:-}" ] || fail "${dirs[i]} is not refused for the time before the restart"
  [ -n "${cleaned[i]:-}" ] || fail "${dirs[i]} is not refused for the history clean-ups"
done
[ "$unexpected" -eq 0 ] || exit 1
echo "short-runs.sh: verdict agree refused all 9 folders for being short, and for nothing else"
