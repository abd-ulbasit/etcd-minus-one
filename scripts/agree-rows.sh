#!/usr/bin/env bash
# agree-rows.sh EVENT FOLDER: ask "verdict agree" about the nine runs of each row in FOLDER/runs, and
# keep what it says about row N in FOLDER/rowN.txt. It passes only if every row agrees. EVENT is that
# of the workflow: on a pull_request the runs are short, and it passes only if every row is refused,
# and for that alone (scripts/short-runs.sh). verdict and the alert rules are those under .lab/.
#
# It exists for the last job of rows.yml. If it were wrong, a row could be left out or a refusal
# passed over, or an answer of rows 2 to 9 could be printed into a public log, where a reader who
# wants to predict it first would meet it.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: scripts/agree-rows.sh EVENT FOLDER" >&2 && exit 2; }
event=$1 folder=$2
failed=0
for row in 1 2 3 4 5 6 7 8 9; do
  file=$folder/row$row.txt status=0
  # A pattern that finds nothing stays as it is: one folder that is not there, which is refused.
  runs=("$folder/runs/row$row-"*)
  # For row 1 standard error holds what etcd's validator prints. For the others verdict puts that into
  # -o itself. Standard error goes into a file for every row, never into the log.
  .lab/bin/verdict agree -rules .lab/kube-prometheus-stack-* -o "$file" "$row" "${runs[@]}" \
    2>"$folder/row$row.stderr" || status=$?
  # Row 1 is public: what it says is printed. The others say only accepted or refused.
  [ "$row" != 1 ] || [ ! -f "$file" ] || cat "$file"
  if [ "$status" -gt 1 ]; then
    echo "agree-rows.sh: row $row: verdict gave no verdict, exit $status, see $folder/row$row.stderr" >&2
    failed=1
  elif [ "$event" != pull_request ]; then
    [ "$status" -eq 0 ] || failed=1
  elif [ "$status" -ne 1 ]; then
    echo "agree-rows.sh: row $row: verdict agree accepted short runs" >&2
    failed=1
  else
    scripts/short-runs.sh "$row" "$file" "${runs[@]}" || failed=1
  fi
done
exit "$failed"
