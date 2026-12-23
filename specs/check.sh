#!/usr/bin/env bash
# Check the model: the promise holds, every planted break is caught, and the interesting case is reachable.
# Usage: specs/check.sh          all of it
#        specs/check.sh NAME     one break, and print the shortest story that goes wrong
# Needs: Java 17 or newer and Node 20 or newer. The first run downloads the checker (about 240 MB).
set -euo pipefail
cd "$(dirname "$0")"

SPEC=watch PROMISE=copyIsTrue REACHABLE=neverAllHappened
BREAKS=(drop overtake unsynced)

java -version >/dev/null 2>&1 || { echo "Java is needed. On a Mac: export PATH=/opt/homebrew/opt/openjdk/bin:\$PATH" >&2; exit 2; }
[ -d node_modules ] || npm ci --silent
out=$(mktemp -d)
trap 'rm -rf "$out" _apalache-out' EXIT
port=$((20000 + $$ % 20000)) # the checker talks to a helper on this port; two runs must not share one

# verify MODULE INVARIANT: prints "holds" or "broken"; anything else is an error in the tool or the model.
verify() {
  JVM_ARGS=-Xmx2G npx --no-install quint verify "$SPEC.qnt" --main="$1" --invariant="$2" --backend=tlc \
    --server-endpoint="localhost:$port" >"$out/log" 2>&1 || true
  if grep -q '\[ok\]' "$out/log"; then echo holds
  elif grep -q '\[violation\]' "$out/log"; then echo broken
  else cat "$out/log" >&2; exit 2; fi
}

# story MODULE: each step from the last check, with only what it changed.
story() {
  sed -n '/^State 1:/,/states generated/p' "$out/log" | sed "s/$1_${SPEC}_//g; s/ |-> /: /g" | awk '
    /^State/ { n++; sub(/^State [0-9]+: </, ""); sub(/ line .*/, ""); if (n > 1) printf "%d. %s\n", n - 1, $0; next }
    /^\/\\/ { name = $2; if (n > 1 && was[name] != $0) print "      " substr($0, 4); was[name] = $0 }'
}

# expect WANTED MODULE INVARIANT MEANING
expect() {
  local got; got=$(verify "$2" "$3")
  printf '%-7s %-12s %s (%s)\n' "$([ "$got" = "$1" ] && echo ok || echo WRONG)" "$2" "$4" "$got"
  [ "$got" = "$1" ]
}

if [ $# -gt 0 ]; then
  [ "$(verify "$1" "$PROMISE")" = broken ] || { echo "$1: the promise holds, so there is no story"; exit 0; }
  story "$1"
  exit 0
fi

npx --no-install quint typecheck "$SPEC.qnt"
failed=0
expect holds intact "$PROMISE" "nothing removed: the promise holds" || failed=1
grep -oE '[0-9]+ distinct states' "$out/log" | tail -1 | sed 's/^/        checked every reachable state: /'
expect broken intact "$REACHABLE" "the interesting case is reachable" || failed=1
for b in "${BREAKS[@]}"; do expect broken "$b" "$PROMISE" "planted break is caught" || failed=1; done
exit $failed
