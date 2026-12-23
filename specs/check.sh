#!/usr/bin/env bash
# Check the model: the promise holds, every planted break is caught, and the interesting case is reachable.
# Then check that the saved stories are what the model gives (stories.sh).
# Usage: specs/check.sh          all of it
#        specs/check.sh NAME     one break, and print the shortest story that goes wrong
# Needs: Java 21 or newer and Node 22 or newer. The first run downloads the checker (about 240 MB).
set -euo pipefail
cd "$(dirname "$0")"

SPEC=watch PROMISE=copyIsTrue REACHABLE=neverAllHappened
BREAKS=(drop overtake unsynced)

# The checker is compiled for Java 21. An older one fails with an error that looks like a broken model.
java=$(java -version 2>&1 | sed -n 's/.* version "\([0-9]*\).*/\1/p') || java=
[ "${java:-0}" -ge 21 ] || { echo "Java 21 or newer is needed. On a Mac: export PATH=/opt/homebrew/opt/openjdk/bin:\$PATH" >&2; exit 2; }
[ node_modules/.package-lock.json -nt package-lock.json ] || npm ci --silent
out=$(mktemp -d)
trap 'rm -rf "$out" _apalache-out' EXIT
port=$((20000 + $$ % 20000)) # the checker talks to a helper on this port; two runs must not share one
echo '{"maxHeap": "-Xmx1G"}' >"$out/tlc.json" # quint's own default is 8 GB, too much for a small machine

# quint runs the checker it downloads without checking it, so fetch and check it here first.
# quint cannot unpack a download of its own at all: package.json gives it tar 8, because every tar 7 has open
# security alerts. "Downloading Apalache" and then "error: error" means that the version below is not the one
# quint wants. Remove the override once quint accepts tar 8.
APALACHE=0.62.4 # the version quint 0.35.0 asks for; change both together
SHA256=8ac8488422c30d552735bae11b92a2d014d8e02e8608702acc08f9a2d8a9abb2
dist=${QUINT_HOME:-$HOME/.quint}/apalache-dist-$APALACHE
if [ ! -d "$dist/apalache" ]; then
  curl -fsSL -o "$out/apalache.tgz" "https://github.com/apalache-mc/apalache/releases/download/v$APALACHE/apalache.tgz"
  echo "$SHA256  $out/apalache.tgz" | shasum -a 256 -c - >/dev/null
  mkdir -p "$dist" && tar -xzf "$out/apalache.tgz" -C "$dist"
fi

# verify MODULE INVARIANT: prints "holds" or "broken"; anything else is an error in the tool or the model.
verify() {
  JVM_ARGS=-Xmx2G npx --no-install quint verify "$SPEC.qnt" --main="$1" --invariant="$2" --backend=tlc \
    --tlc-config="$out/tlc.json" --server-endpoint="localhost:$port" >"$out/log" 2>&1 || true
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
  got=$(verify "$1" "$PROMISE") || exit 2 # a misspelled name is an error, not a pass
  [ "$got" = broken ] || { echo "$1: the promise holds, so there is no story"; exit 0; }
  story "$1"
  exit 0
fi

npx --no-install quint typecheck "$SPEC.qnt"
failed=0
expect holds intact "$PROMISE" "nothing removed: the promise holds" || failed=1
grep -oE '[0-9]+ distinct states' "$out/log" | tail -1 | sed 's/^/        checked every reachable state: /'
expect broken intact "$REACHABLE" "the interesting case is reachable" || failed=1
for b in "${BREAKS[@]}"; do expect broken "$b" "$PROMISE" "planted break is caught" || failed=1; done
# The saved stories must still be what the model gives.
./stories.sh || failed=1
exit $failed
