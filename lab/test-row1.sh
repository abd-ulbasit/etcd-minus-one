#!/usr/bin/env bash
# Check lab/collect.sh and lab/row1.sh. lab/test.sh sources this and lends it "fail", "said", "free",
# T, ROOT, LAB and ports.
#
# It exists so that neither file grows too long. If it were wrong, a home path could be published,
# half a run could look whole, or a stopped row could leave its servers running.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

# What lab/collect.sh takes and refuses. No server is needed. What must be refused is put together
# here, so that this file does not hold it: scripts/check-text.sh would refuse it too.
raw=$T/raw
whole=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/observation.jsonl b/metrics.jsonl
  b/apiserver-1.log b/apiserver-2.log)
fresh() {
  rm -rf "$raw" "$T/got" "$T/got.partial"
  mkdir -p "$raw/a/saved" "$raw/b"
  for file in "${whole[@]}"; do echo "nothing to hide" >"$raw/$file"; done
}
collect() { "$ROOT/lab/collect.sh" "$raw" "$T/got" >"$T/out" 2>&1; }
fresh
collect || { cat "$T/out" >&2; fail "collect refused a clean folder"; }
[ -f "$T/got/want.json" ] || fail "collect did not keep want.json"
for file in "${whole[@]:1}"; do
  [ "$(gzip -dc "$T/got/$file.gz")" = "nothing to hide" ] || fail "collect did not keep $file, gzipped"
done
! collect || fail "collect wrote over a folder that was there"
said "already there"
# refuses TEXT: the folder is not taken, for this reason, and nothing that looks collected is left.
refuses() {
  ! collect || fail "collect took a folder that it must refuse: $1"
  said "$1"
  { [ ! -e "$T/got" ] && [ ! -e "$T/got.partial" ]; } || fail "collect refused and still left a folder: $1"
}
planted() { # FILE WHAT TEXT
  fresh
  printf 'first\n%s\n' "$3" >"$raw/$1"
  refuses "$1:2: $2"
  ! grep -qF -- "$3" "$T/out" || fail "collect printed what it must keep to itself"
}
planted b/apiserver-2.log "home folder path" "$(printf 'open /%s/someone/x' Users)"
planted a/saved/result.json "home folder path" "$(printf '"/%s/someone/x"' home)"
planted b/metrics.jsonl "email address" "$(printf 'someone%sexample.org' @)"
planted want.json "token or private key" "$(printf 'BEGIN %s KEY' PRIVATE)"
fresh
gzip -n "$raw/b/apiserver-1.log"
cp "$raw/b/apiserver-1.log.gz" "$raw/b/apiserver-1.log"
refuses "b/apiserver-1.log.gz is zipped"
fresh
ln -s /nowhere "$raw/b/extra"
refuses "b/extra is neither a file nor a folder"
for file in "${whole[@]}"; do
  fresh
  rm "$raw/$file"
  refuses "$file is missing"
done

# A collecting that fails half way, here at the gzip, leaves no folder that looks whole.
mkdir -p "$T/no-gzip"
printf '#!/bin/sh\nexit 1\n' >"$T/no-gzip/gzip"
chmod +x "$T/no-gzip/gzip"
fresh
! PATH="$T/no-gzip:$PATH" collect || fail "collect passed although gzip failed"
[ ! -e "$T/got" ] || fail "collect failed half way and left a folder that looks whole"

# lab/row1.sh from end to end, in seconds: a go that is first in PATH puts stand-ins in place of
# judge, observe and verdict. minus and the servers are the real ones. FAIL_A or FAIL_B names a
# variant whose client writes all its files and then fails; REFUSE one that verdict refuses.
mkdir -p "$T/stand-ins"
cat >"$T/stand-ins/go" <<'EOF'
#!/usr/bin/env bash
case "$1 $*" in
  version*) ;;
  *./cmd/verdict*) for name in judge observe verdict; do cp "$(dirname "$0")/program" "$3/$name"; done ;;
  *) exec "$REAL_GO" "$@" ;;
esac
EOF
cat >"$T/stand-ins/program" <<'EOF'
#!/usr/bin/env bash
set -e
name=${0##*/}
if [ "$name" = verdict ]; then
  case $2 in */"${REFUSE:-}"-*) echo "refused by the stand-in"; exit 1 ;; esac
  echo "accepted by the stand-in"
  exit 0
fi
while [ $# -gt 1 ]; do
  case $1 in
    -save) out=$2 failing=${FAIL_A:-} ;;
    -out) out=$2 failing=${FAIL_B:-} ;;
    -expect) expect=$2 ;;
    -minutes) minutes=$2 ;;
    -restart-command) restart=$2 ;;
  esac
  shift
done
mkdir -p "$out"
if [ "$name" = judge ]; then
  echo "expects $expect" >"$out/result.json"
else
  echo "minutes $minutes" >"$out/observation.jsonl"
  echo none >"$out/metrics.jsonl"
  sh -c "$restart" # for apiserver-2.log, and so that the command is tried
fi
case $out in */"$failing"-*) exit 1 ;; esac
EOF
chmod +x "$T/stand-ins/go" "$T/stand-ins/program"
results=$T/row1
row1() { ROW1_OUT=$results ROW1_NAME=test-row1 PORT_BASE=$ports "$ROOT/lab/row1.sh" "$@"; }
stood_in() { REAL_GO="$(command -v go)" PATH="$T/stand-ins:$PATH" ROW1_MINUTES=1 row1 "$@" >"$T/out" 2>&1; }
nothing_collected() { [ -z "$(ls -A "$results" 2>/dev/null)" ] || fail "a failed row1 left $(ls "$results") in its results"; }
rm -rf "$LAB"/test-row1*

for minutes in 0 abc; do
  status=0
  ROW1_MINUTES=$minutes row1 clean >"$T/out" 2>&1 || status=$?
  [ "$status" -eq 2 ] || { cat "$T/out" >&2; fail "ROW1_MINUTES=$minutes: exit $status, want 2"; }
  said "ROW1_MINUTES $minutes: want a whole number"
  ! grep -q "started" "$T/out" || fail "row1 started something with ROW1_MINUTES=$minutes"
done

# A step that fails collects nothing, even when all its files are there, and does not stop the other.
! FAIL_A="break" FAIL_B=twin stood_in break twin || { cat "$T/out" >&2; fail "row1 passed although both its variants failed"; }
said "break: run A failed"
said "twin: run A done"
said "twin: run B failed"
said "too short to count"
nothing_collected
grep -q '"variant": "break"' "$LAB"/test-row1-raw/break-*/want.json || fail "no want.json for the failed break"

# One refusal is enough for an error, also when the variant after it is accepted.
! REFUSE="break" stood_in break clean || { cat "$T/out" >&2; fail "row1 passed although verdict refused the break"; }
said "refused by the stand-in"
said "accepted by the stand-in"
stood_in twin || { cat "$T/out" >&2; fail "row1 failed although its one variant was accepted"; }
# Each variant ran under its own flag, with the name that etcd's checker must give and the minutes.
ran_as() { # VARIANT NAME FLAG
  local dir part
  dir=$(echo "$results/$1"-*)
  [ "$(cat "$dir/want.json")" = "{\"row\": 1, \"variant\": \"$1\", \"run\": \"${dir##*-}\"}" ] ||
    fail "$1: want.json does not say what this run is"
  for part in a b; do
    [[ $(gzip -dc "$dir/$part/minus.jsonl.gz" | sed -n 1p) == *$3* ]] || fail "$1: run $part did not run with $3"
  done
  [ "$(gzip -dc "$dir/a/saved/result.json.gz")" = "expects $2" ] || fail "$1: etcd's checker is not expected to say $2"
  [ "$(gzip -dc "$dir/b/observation.jsonl.gz")" = "minutes 1" ] || fail "$1: the client of run B did not get the minutes"
}
target='"target":"DELETE:/registry/configmaps/default/ghost"'
ran_as break Reliable "$target,\"late_us\":0"
ran_as twin pass "$target,\"late_us\":2000000"
ran_as clean pass '"flag":""'
ids=("$results"/*)
[ "$(printf '%s\n' "${ids[@]##*-}" | sort -u | wc -l)" -eq 3 ] || fail "row1 gave two runs the same ID"
rm -rf "$results" "$LAB"/test-row1* # go does not build over a stand-in
free "$ports"
free $((ports + 4))

# Stopped half way, row1 must take the servers of every variant with it. A variant that the signal
# does not reach goes on to its end, which with 1 minute comes soon enough for a test.
# Not through row1 above: $! must be the script itself and not a shell around it.
ROW1_OUT=$results ROW1_NAME=test-row1 ROW1_MINUTES=1 PORT_BASE=$ports "$ROOT/lab/row1.sh" clean twin >"$T/out" 2>&1 & stopped=$!
for variant in clean twin; do
  while kill -0 "$stopped" 2>/dev/null && ! grep -q . "$LAB/test-row1-$variant-b/apiserver.pid" 2>/dev/null; do sleep 0.2; done
done
kill -0 "$stopped" 2>/dev/null || { cat "$T/out" >&2; fail "row1 ended before its kube-apiservers were up"; }
kill -TERM "$stopped"
status=0
wait "$stopped" || status=$?
[ "$status" -ne 0 ] || fail "a stopped row1 says that all went well"
said "stopped by a signal, nothing collected from the unfinished variants, files are in .lab/test-row1-raw"
! grep -q "run B done" "$T/out" || { cat "$T/out" >&2; fail "a variant of a stopped row1 went on to its end"; }
free "$ports"
free $((ports + 4))
nothing_collected
rm -rf "$LAB"/test-row1*
