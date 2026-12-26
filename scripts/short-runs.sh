#!/usr/bin/env bash
# short-runs.sh ROW FILE DIR...: read FILE, what "verdict agree" wrote about the nine short runs DIR of
# the row, and pass only if it refused them for being short and for nothing else. A pull request that
# changes the workflow of the evidence runs makes runs of 2 minutes, which can never count. What they
# can show is that everything else about them is right.
#
# If it were wrong, the workflow could be merged with a fault in it that only the long runs would
# show. So every line must be one that is expected here: a line this script does not know fails it.
# The words are those of internal/agree. For rows 2 to 9 the file holds answers that a reader may want
# to predict first, and the log is public, so this script names a line by its number and never prints it.
set -euo pipefail

fail() { echo "short-runs.sh: $1" >&2 && exit 1; }
[ $# -ge 2 ] || fail "usage: scripts/short-runs.sh ROW FILE DIR..."
row=$1 file=$2
shift 2
[[ $row =~ ^[1-9]$ ]] || fail "row $row: want 1 to 9"
[ $# -eq 9 ] || fail "row $row: want 9 folders, got $#"
[ -r "$file" ] || fail "row $row: cannot read $file"

# What the row does to ghost.
changes=(delete update create create update create create update update)
change=${changes[row - 1]}
# A quick run cleans up history every 20 seconds, which in 2 minutes is a few times, never 5 minutes
# apart. Row 9 keeps 5 minutes, so it sees none. Another number is a fault in the lab, not shortness.
counts='[4-7]' && [ "$row" != 9 ] || counts=0
length="^2m[0-9]+(\.[0-9]+)?s between the $change and the restart, want 20m0s or more\$"
cleanups="^no two history clean-ups about 5 minutes apart between the $change and the restart: $counts successful Compact calls there\$"

dirs=("$@")
judged=() long=() cleaned=() unexpected=0 number=0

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
  echo "short-runs.sh: not a reason of shortness: $file line $number" >&2
  unexpected=1
}

while IFS= read -r line || [ -n "$line" ]; do
  number=$((number + 1))
  take "$line"
done <"$file"
[ "$number" -gt 0 ] || fail "row $row: verdict agree wrote nothing into $file"

# A folder without both reasons was not measured, or agree accepted it.
for i in "${!dirs[@]}"; do
  [ -n "${judged[i]:-}" ] || fail "${dirs[i]} was not judged"
  [ -n "${long[i]:-}" ] || fail "${dirs[i]} is not refused for the time before the restart"
  [ -n "${cleaned[i]:-}" ] || fail "${dirs[i]} is not refused for the history clean-ups"
done
[ "$unexpected" -eq 0 ] || exit 1
echo "short-runs.sh: verdict agree refused all 9 folders of row $row for being short, and for nothing else"
