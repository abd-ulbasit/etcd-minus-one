#!/usr/bin/env bash
# Check lab/cluster/alerts.sh.
# Usage: lab/test-alerts.sh quick  with stand-ins for Docker, needs jq: "make baseline" runs it
#
# It exists because the table says who noticed a break, and alerts are part of that. If alerts.sh were
# wrong without a test noticing, no alert could mean that nothing was measured, or a key or a container
# could be left behind.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
T=$LAB/test-alerts

bad() { echo "lab/test-alerts.sh: $1" >&2; exit 1; }
# exits STATUS TEXT COMMAND...: the command ends with STATUS and says TEXT.
exits() {
  local want=$1 text=$2 status=0
  shift 2
  "$@" >"$T/out" 2>&1 || status=$?
  [ "$status" -eq "$want" ] || { cat "$T/out" >&2; bad "exit $status, want $want: $*"; }
  grep -qE -- "$text" "$T/out" || { cat "$T/out" >&2; bad "the output does not say: $text"; }
}
# caught TEXT CHECK...: a check of this test, on a planted mistake, must fail and say TEXT.
caught() {
  local text=$1
  shift
  if ("$@") >"$T/caught" 2>&1; then cat "$T/caught" >&2; bad "the planted mistake was not caught: $*"; fi
  grep -qE -- "$text" "$T/caught" || { cat "$T/caught" >&2; bad "$* fails, but does not say: $text"; }
  echo "plant caught by $1: $(grep -E -- "$text" "$T/caught" | head -n 1 | head -c 300)"
}

rm -rf "$T"
mkdir -p "$T"
[ "$*" = quick ] || bad "usage: lab/test-alerts.sh quick"
# shellcheck source=lab/test-alerts-quick.sh
source "$ROOT/lab/test-alerts-quick.sh"
echo "the quick checks of lab/test-alerts.sh passed"
