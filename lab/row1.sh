#!/usr/bin/env bash
# Run row 1 (no change is skipped) and judge it. Usage: lab/row1.sh break|twin|clean...
# It is lab/rows.sh for row 1, under the names that .github/workflows/row1.yml reads: the results in
# .lab/row1/VARIANT-ID. ROW1_MINUTES is the time from the delete to the restart, 20 by default.
# ROW1_OUT moves the results, ROW1_NAME the folders under .lab/. PORT_BASE is as in lab/rows.sh.
#
# It exists because the workflow of the evidence runs calls it. If it were wrong, the workflow would
# run something else than row 1, or look for its files where they are not.
set -euo pipefail
[ $# -gt 0 ] || { echo "usage: lab/row1.sh break|twin|clean..." >&2; exit 2; }
pairs=()
for variant in "$@"; do
  case $variant in
    break | twin | clean) pairs+=("1:$variant") ;;
    *) echo "lab/row1.sh: unknown variant $variant: want break, twin or clean" >&2; exit 2 ;;
  esac
done
ROWS_ROW1=1 ROWS_QUICK='' ROWS_NAME=${ROW1_NAME:-row1} ROWS_MINUTES=${ROW1_MINUTES:-20} ROWS_OUT=${ROW1_OUT:-} \
  exec "$(dirname "$0")/rows.sh" "${pairs[@]}"
