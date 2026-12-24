#!/usr/bin/env bash
# Run row 1 (no change is skipped) and judge it. Usage: lab/row1.sh break|twin|clean...
# Each variant does run A, then run B, is collected into .lab/row1/VARIANT-ID and judged by
# "verdict run". Several variants run side by side, each in its own folders and on its own four
# ports from PORT_BASE (17300 by default). ROW1_MINUTES is the time from the delete to the restart,
# 20 by default. ROW1_OUT moves the results, ROW1_NAME the folders under .lab/.
#
# It exists so that a whole row is one command. If it were wrong, a run could be judged under
# another variant's flag, or a step could fail and still leave something that looks like a run.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
self=$ROOT/lab/row1.sh
name=${ROW1_NAME:-row1}
minutes=${ROW1_MINUTES:-20}
bin=$LAB/$name-bin

# The two commands that run inside lab/run.sh, while its servers are up.
case ${1:-} in
  in-a) # RAW NAME: etcd's test client, and the name its checker is expected to give
    exec "$bin/judge" -endpoint "127.0.0.1:$MINUS_PORT" -data-dir "$RUN/etcd-data" \
      -save "$2/a/saved" -run "$RUN_ID" -expect "$3" ;;
  in-b) # RAW: the client of run B. sh runs the restart command, hence the quotes around the path.
    exec "$bin/observe" -server "https://127.0.0.1:$API_PORT" -pki "$RUN/pki" -out "$2/b" -run "$RUN_ID" \
      -minutes "$minutes" -restart-command "'$ROOT/lab/apiserver.sh' restart" ;;
esac

[ $# -gt 0 ] || { echo "usage: lab/row1.sh break|twin|clean..." >&2; exit 2; }
for variant in "$@"; do
  case $variant in
    break | twin | clean) ;;
    *) echo "lab/row1.sh: unknown variant $variant: want break, twin or clean" >&2; exit 2 ;;
  esac
done
# Now, not when cmd/observe reads it after run A and the start of the API server.
[[ $minutes =~ ^[1-9][0-9]*$ ]] || { echo "ROW1_MINUTES $minutes: want a whole number, at least 1" >&2; exit 2; }
port=${PORT_BASE:-17300}
# A single port or a flag left in the shell would change what runs, or make two variants collide.
unset ETCD_PORT ETCD_PEER_PORT MINUS_PORT API_PORT RUN_NAME RUN_ID MINUS_FLAGS COMPACTION

too_short() {
  [ "$minutes" -ge 20 ] ||
    echo "This run is too short to count: $minutes minutes from the delete to the restart, not 20. It is not evidence."
}

# step VARIANT WHAT COMMAND...: run it with its output in the log of the variant, and say how long
# it took. COMMAND runs under "if", where set -e does not work: it must chain its parts with &&.
step() {
  local variant=$1 what=$2 start=$SECONDS
  shift 2
  echo "$variant: $what started" >&2
  if "$@" >>"$log" 2>&1; then
    echo "$variant: $what done in $((SECONDS - start))s" >&2
    return 0
  fi
  echo "$variant: $what failed after $((SECONDS - start))s. The end of ${log#"$ROOT"/}:" >&2
  tail -n 15 "$log" >&2
  echo "$variant: nothing was collected. What there is stays in ${raw#"$ROOT"/} and .lab/$name-$variant-*" >&2
  exit 1
}

# shellcheck disable=SC2329 # step calls run_a and run_b
run_a() { # VARIANT PORT FLAGS NAME
  env RUN_NAME="$name-$1-a" PORT_BASE="$2" RUN_ID="$id" ${3:+"MINUS_FLAGS=$3"} \
    "$ROOT/lab/run.sh" etcd "$self" in-a "$raw" "$4" &&
    cp "$LAB/$name-$1-a/minus.jsonl" "$raw/a/"
}
# shellcheck disable=SC2329
run_b() { # VARIANT PORT FLAGS
  env RUN_NAME="$name-$1-b" PORT_BASE="$2" RUN_ID="$id" ${3:+"MINUS_FLAGS=$3"} \
    "$ROOT/lab/run.sh" all "$self" in-b "$raw" &&
    cp "$LAB/$name-$1-b/"{minus.jsonl,apiserver-1.log,apiserver-2.log} "$raw/b/"
}

# one VARIANT PORT: the whole of one variant. Progress goes to stderr, the verdict to stdout.
one() {
  local variant=$1 flags="-skip-change=DELETE:/registry/configmaps/default/ghost" expect=pass dest status=0
  case $variant in
    break) expect=Reliable ;;
    twin) flags="$flags -late=2s" ;;
    clean) flags="" ;;
  esac
  id=$(openssl rand -hex 6)
  raw=$LAB/$name-raw/$variant-$id
  log=$raw.log
  dest=${ROW1_OUT:-$LAB/row1}/$variant-$id
  mkdir -p "$raw/a" "$raw/b"
  # Written before anything starts: it says what the run was meant to be, not how it came out.
  printf '{"row": 1, "variant": "%s", "run": "%s"}\n' "$variant" "$id" >"$raw/want.json"
  step "$variant" "run A" run_a "$variant" "$2" "$flags" "$expect"
  [ "$variant" != break ] || flags="" # planted: run B of the break loses its flag
  step "$variant" "run B" run_b "$variant" "$2" "$flags"
  step "$variant" "collecting" "$ROOT/lab/collect.sh" "$raw" "$dest"
  rm -rf "$raw"
  # stderr goes to the log: etcd's validator prints a long diff there.
  "$bin/verdict" run "${dest#"$ROOT"/}" 2>>"$log" || status=$?
  echo "the run is in ${dest#"$ROOT"/}"
  return "$status"
}

cd "$ROOT" # so that the verdict names folders from here, without a home path
echo "row 1 ($*), $minutes minutes from the delete to the restart"
too_short
"$ROOT/lab/fetch.sh" envtest # once, not once for each variant
mkdir -p "$bin" "$LAB/$name-raw"
go build -o "$bin/" ./cmd/judge ./cmd/observe ./cmd/verdict
[[ $(go version -m "$bin/verdict") == *vcs.revision* ]] ||
  echo "These programs carry no commit (Go leaves it out in a linked worktree). verdict agree will refuse these runs."

# Each variant runs at the head of its own process group, as in lab/run.sh, so that stopping this
# script reaches all that a variant has started. lab/run.sh then stops its servers.
out=$(mktemp -d "$LAB/$name-raw/out.XXXXXX")
pids=()
interrupted=0
# shellcheck disable=SC2329 # the trap calls it
stop() {
  interrupted=1
  local pid
  for pid in "${pids[@]}"; do kill -TERM -- "-$pid" 2>/dev/null || true; done
}
trap stop HUP INT TERM
i=0
for variant in "$@"; do
  set -m
  (trap 'exit 143' HUP INT TERM; one "$variant" $((port + 4 * i))) >"$out/$i" &
  pids+=($!)
  set +m
  i=$((i + 1))
done
failed=0
for i in "${!pids[@]}"; do
  # A trapped signal ends "wait" early, and the variant may still be stopping its servers.
  while :; do
    status=0
    wait "${pids[i]}" || status=$?
    kill -0 "${pids[i]}" 2>/dev/null || break
  done
  [ "$status" -eq 0 ] || failed=1
  [ ! -s "$out/$i" ] || { echo; cat "$out/$i"; }
done
rm -rf "$out"
echo
too_short
if [ "$interrupted" -ne 0 ]; then
  echo "lab/row1.sh: stopped by a signal, nothing collected from the unfinished variants, files are in .lab/$name-raw" >&2
  exit 130
fi
exit "$failed"
