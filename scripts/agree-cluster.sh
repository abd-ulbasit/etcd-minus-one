#!/usr/bin/env bash
# agree-cluster.sh FOLDER: ask "verdict agree" about the nine runs of each row of a cluster in
# FOLDER/runs. FOLDER/rowN.json is its verdict, and FOLDER/rowN.out and rowN.stderr what it printed. Of
# all that, the one line that begins with "cluster" gets into the log. It passes only if every row
# agrees. verdict and the alert rules are those under .lab/.
#
# It exists for the last job of cluster.yml. If it were wrong, a row could be left out or a refusal
# passed over, or an answer could be printed into a public log.
set -euo pipefail
[ $# -eq 1 ] || { echo "usage: scripts/agree-cluster.sh FOLDER" >&2 && exit 2; }
folder=$1
failed=0
for row in 1 4 5 7; do
  status=0
  # A pattern that finds nothing stays as it is: one folder that is not there, which is refused.
  .lab/bin/verdict agree -o "$folder/row$row.json" -rules .lab/kube-prometheus-stack-* "$row" \
    "$folder/runs/row$row-"* >"$folder/row$row.out" 2>"$folder/row$row.stderr" || status=$?
  # Without one folder of a cluster verdict takes the row for one on a single API server.
  grep '^cluster' "$folder/row$row.out" || echo "agree-cluster.sh: row $row: no run of a cluster was there to judge"
  if [ "$status" -gt 1 ]; then
    echo "agree-cluster.sh: row $row: verdict gave no verdict, exit $status, see row$row.stderr in the artifact" >&2
  fi
  [ "$status" -eq 0 ] || failed=1
done
exit "$failed"
