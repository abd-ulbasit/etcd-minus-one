#!/usr/bin/env bash
# Check lab/rows.sh, lab/row1.sh and "make rows". lab/test.sh sources this and lends it "fail",
# "said", "free", "refused", T, ROOT, LAB and ports.
#
# It exists because one command makes the runs of a row. If it were wrong, a run could be judged
# under another row's flag, the answers of a row could be printed before anybody has predicted them,
# or a stopped row could leave its servers running.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

# Stand-ins: a go that is first in PATH builds them in place of judge, observe and verdict. Each
# client writes down how it was called. FAIL_A or FAIL_B names a run whose client writes all its
# files and then fails; REFUSE one that verdict refuses; NO_VERDICT one for which verdict gives none;
# FAIL_BUILD a program that go cannot build.
mkdir -p "$T/stand-ins"
cat >"$T/stand-ins/go" <<'EOT'
#!/usr/bin/env bash
[ -z "${FAIL_BUILD:-}" ] || [[ "$*" != *"$FAIL_BUILD"* ]] || exit 1
[[ "$*" != build*cmd/minus ]] || echo "$*" >>"$(dirname "$0")/minus-builds"
case "$1 $*" in
  version*) ;;
  *./cmd/verdict*) for name in judge observe verdict; do cp "$(dirname "$0")/program" "$3/$name"; done ;;
  *cmd/minus) if [ -f go.mod ]; then exec "$REAL_GO" "$@"; else printf '#!/bin/sh\n' >"$3" && chmod +x "$3"; fi ;;
  *) exec "$REAL_GO" "$@" ;;
esac
EOT
cat >"$T/stand-ins/program" <<'EOT'
#!/usr/bin/env bash
set -e
name=${0##*/}
if [ "$name" = verdict ]; then # verdict run [-o FILE] DIR
  word=accepted status=0
  case ${!#} in */"${NO_VERDICT:-}"-*) echo "the stand-in cannot judge" >&2 && exit 2 ;; esac
  case ${!#} in */"${REFUSE:-}"-*) word=refused status=1 ;; esac
  if [ "$2" = -o ]; then
    echo details >"$3"
    echo "$word by the stand-in, see $3"
  else
    echo "$word by the stand-in"
  fi
  exit "$status"
fi
all=$(sed "s|/[^ ']*|PATH|g" <<<"$*") etcd="" # no home folder, or collect would refuse the run
while [ $# -gt 1 ]; do
  case $1 in
    -save) out=$2 failing=${FAIL_A:-} ;;
    -out) out=$2 failing=${FAIL_B:-} ;;
    -restart-command) restart=$2 ;;
    -etcd-command) etcd=$2 ;;
  esac
  shift
done
mkdir -p "$out"
echo "words of $name"
[ -z "$etcd" ] || sh -c "$etcd copy" # as row 7 calls it, to see that it reaches this run's etcd
if [ "$name" = judge ]; then
  echo "$all" >"$out/result.json"
else
  echo "$all" >"$out/observation.jsonl"
  echo none >"$out/metrics.jsonl"
  sh -c "$restart" # for apiserver-2.log, and so that the command is tried
fi
case $out in */"$failing"-*) exit 1 ;; esac
EOT
chmod +x "$T/stand-ins/go" "$T/stand-ins/program"
real_go=$(command -v go)
unset MINUS_BIN ROWS ROWS_OUT ROWS_NAME ROWS_MINUTES ROWS_QUICK ROWS_ROW1

# lab/run.sh takes a minus that was built before, and never builds one in place of a bad one.
for bad in "" /nowhere "$T"; do
  refused 2 "MINUS_BIN=$bad" "MINUS_BIN '$bad': not a program"
done
[ ! -e "$LAB/test-refused" ] || fail "run.sh set up a run although its MINUS_BIN is no program"

# Every row and variant, with no server: a copy of the scripts whose run.sh only writes down what it
# was given. The copy of the Makefile is for "make rows".
tree=$T/tree
mkdir -p "$tree/lab" "$tree/scripts"
cp "$ROOT/lab/"{rows.sh,row1.sh,env.sh,collect.sh} "$tree/lab/"
cp "$ROOT/scripts/check-text.sh" "$tree/scripts/"
cp "$ROOT/Makefile" "$tree/"
printf '#!/bin/sh\n' >"$tree/lab/fetch.sh"
printf '#!/bin/sh\n' >"$tree/lab/apiserver.sh"
cat >"$tree/lab/etcd.sh" <<'EOT'
#!/usr/bin/env bash
echo "etcd $RUN_NAME $1" >>"$(dirname "$0")/../etcd.txt"
EOT
cat >"$tree/lab/run.sh" <<'EOT'
#!/usr/bin/env bash
set -e
source "$(dirname "$0")/env.sh"
shift
mkdir -p "$RUN"
echo "$RUN_NAME $PORT_BASE ${COMPACTION:-none} ${MINUS_BIN:-none} ${MINUS_FLAGS:-none}" \
  "$ETCD_PORT $ETCD_PEER_PORT $MINUS_PORT $API_PORT" >>"$ROOT/runs.txt"
: >"$RUN/minus.jsonl"
: >"$RUN/apiserver-1.log"
: >"$RUN/apiserver-2.log"
"$@"
EOT
chmod +x "$tree/lab/"*.sh
forget() { rm -rf "$tree/.lab" "$tree/runs.txt" "$tree/etcd.txt"; }
# in_tree COMMAND...: run it in the copy, with the stand-ins and ports of their own.
in_tree() { (cd "$tree" && env REAL_GO="$real_go" PATH="$T/stand-ins:$PATH" PORT_BASE=17500 "$@") >"$T/out" 2>&1; }
# says_no STATUS TEXT COMMAND...: refused with this status and reason, and nothing was started.
says_no() {
  local want=$1 text=$2 status=0
  shift 2
  forget
  in_tree "$@" || status=$?
  [ "$status" -eq "$want" ] || { cat "$T/out" >&2; fail "$*: exit $status, want $want"; }
  said "$text"
  [ ! -e "$tree/runs.txt" ] || fail "$*: something was started"
}

says_no 2 'make rows ROWS="2 5".*3 API servers' lab/rows.sh
says_no 2 'make rows-quick ROWS="2 5".*2 a row' lab/rows.sh
for target in rows rows-quick; do
  says_no 2 'make rows ROWS="2 5"' make "$target"
done
for pair in 10:break 0:clean 2:brake 2 break 2:break:twin "2:break 3:clean"; do
  says_no 2 "$pair: want ROW:VARIANT" lab/rows.sh 1:clean "$pair"
done
says_no 2 "2:break is there twice" lab/rows.sh 2:break 3:twin 2:break
says_no 2 "1:twin is there twice" lab/row1.sh twin twin
says_no 2 "only row 1" env ROWS_ROW1=1 lab/rows.sh 2:break
says_no 2 "no four ports" env PORT_BASE=65530 lab/rows.sh 1:clean 2:clean
says_no 2 "COMPACTION is set" env COMPACTION=20s lab/rows.sh 2:break
says_no 2 "ROWS_MINUTES 0: want a whole number" env ROWS_MINUTES=0 lab/rows.sh 2:break
says_no 2 "ROW1_MINUTES abc: want a whole number" env ROW1_MINUTES=abc lab/row1.sh clean
says_no 2 "usage: lab/row1.sh break" lab/row1.sh
says_no 2 "unknown variant 2:break" lab/row1.sh 2:break
says_no 1 "." env FAIL_BUILD=./cmd/minus lab/rows.sh 2:break

all=()
for row in 1 2 3 4 5 6 7 8 9; do all+=("$row:break" "$row:twin" "$row:clean"); done
forget
in_tree lab/rows.sh "${all[@]}" || { cat "$T/out" >&2; fail "the stand-in runs of all rows failed"; }
! grep -q "words of" "$T/out" || fail "rows.sh printed what a client says"
! grep -q "too short to count" "$T/out" || fail "a run of 20 minutes is called too short"
! grep -q "Not evidence" "$T/out" || fail "a full run is called no evidence"
[ "$(wc -l <"$tree/runs.txt")" -eq 54 ] || fail "27 runs did not start 54 times"
[ -z "$(find "$tree/.lab/rows-raw" -mindepth 1 -type d)" ] || fail "a run that was collected left its raw folder"
# Without the -a or -b of the part, 27 runs on 27 ports are 27 different lines.
pairs=$(cut -d' ' -f1,2 "$tree/runs.txt" | sed 's/-[ab] / /' | sort -u)
{ [ "$(wc -l <<<"$pairs")" -eq 27 ] && [ "$(cut -d' ' -f2 <<<"$pairs" | sort -u | wc -l)" -eq 27 ]; } ||
  fail "two runs shared their ports, or one changed them between run A and run B: $pairs"
minus=$(cd "$tree" && pwd)/.lab/rows-bin/minus
[ "$(cut -d' ' -f3,4 "$tree/runs.txt" | sort -u)" = "none $minus" ] ||
  fail "a full run did not get the one minus, or got a clean-up interval: $(head -n 1 "$tree/runs.txt")"
[ "$(sort "$tree/etcd.txt")" = "$(printf 'etcd rows-row7-%s copy\n' break-a break-b twin-a twin-b)" ] ||
  fail "the break and the twin of row 7, and no other run, get lab/etcd.sh: $(cat "$tree/etcd.txt")"
# ran ROW VARIANT FLAGS: both runs had these flags and no other, both clients were told the row and
# the variant, and the folder and its verdict say the same.
ran() {
  local dir part id
  dir=$(echo "$tree/.lab/rows/row$1-$2"-*)
  id=${dir##*-}
  [ "$(cat "$dir/want.json")" = "{\"row\": $1, \"variant\": \"$2\", \"run\": \"$id\"}" ] || fail "row $1 $2: want.json: $(cat "$dir/want.json")"
  for part in a b; do
    [ "$(grep "^rows-row$1-$2-$part " "$tree/runs.txt" | cut -d' ' -f5- | sed -E 's/( [0-9]+){4}$//')" = "$3" ] ||
      fail "row $1 $2: run $part did not run with $3"
  done
  for part in a/saved/result.json b/observation.jsonl; do
    [[ "$(gzip -dc "$dir/$part.gz") " == *"-row $1 -variant $2 "* ]] || fail "row $1 $2: $part: the client was not told so"
    [[ $(gzip -dc "$dir/$part.gz") != *-expect* ]] || fail "row $1 $2: the expected name is internal/rows', not ours"
  done
  if [ "$1" -eq 1 ]; then # row 1 is public: its verdict is printed
    [ ! -e "$tree/.lab/rows-verdicts/row$1-$2-$id.txt" ] || fail "row 1 $2: its verdict went into a file"
  else
    said "see .lab/rows-verdicts/row$1-$2-$id.txt"
  fi
}
k=/registry/configmaps/default/ghost
breaks=("-skip-change=DELETE:$k" "-swap-change=UPDATE:$k" "-double-change=CREATE:$k" "-early-progress=CREATE:$k"
  "-drop-condition=UPDATE:$k" "-lose-write=CREATE:$k" none "-answer-compacted=/registry/configmaps/" "-stale-read=UPDATE:$k")
for row in 1 2 3 4 5 6 7 8 9; do
  flag=${breaks[row - 1]} late="${breaks[row - 1]} -late=2s"
  [ "$flag" != none ] || late=none # row 7 has no flag: its twin differs in the second stop of etcd
  ran "$row" break "$flag"
  ran "$row" twin "$late"
  ran "$row" clean none
done

# started NAME MINUTES COMPACTION PAIR...: exactly these runs, so long and with this clean-up.
started() {
  local name=$1 minutes=$2 compaction=$3 pair want=""
  shift 3
  for pair in "$@"; do want+="$name-row${pair%:*}-${pair#*:}-a"$'\n'"$name-row${pair%:*}-${pair#*:}-b"$'\n'; done
  [ "$(cut -d' ' -f1 "$tree/runs.txt" | sort)" = "$(printf '%s' "$want" | sort)" ] || fail "other runs: $(cat "$tree/runs.txt")"
  [ "$(grep -v -- '-row9-' "$tree/runs.txt" | cut -d' ' -f3 | sort -u)" = "$compaction" ] ||
    fail "the clean-up interval is not $compaction"
  [ "$(gzip -dc "$tree/.lab/$name"/*/b/observation.jsonl.gz | grep -c -- "-minutes $minutes ")" -eq $# ] ||
    fail "a run did not get $minutes minutes"
}
forget
in_tree make rows ROWS="2 7" ROWS_QUICK=1 || { cat "$T/out" >&2; fail "make rows failed"; }
started rows 20 none 2:break 2:twin 2:clean 7:break 7:twin 7:clean
forget
in_tree env COMPACTION=9m make rows-quick ROWS="8 3 9" || { cat "$T/out" >&2; fail "make rows-quick failed"; }
started rows 2 20s 8:break 8:twin 3:break 3:twin 9:break 9:twin
# Row 9 reads an old revision: with 20 seconds it may be gone by then. No interval is the usual 5 minutes.
[ "$(grep -- '-row9-' "$tree/runs.txt" | cut -d' ' -f3 | sort -u)" = none ] ||
  fail "row 9 of a quick run does not clean up every 5 minutes: $(cat "$tree/runs.txt")"
said "too short to count: 2 minutes"
said "Not evidence"

# What is left in the shell must not reach a run: a flag would break a clean run, a port would make
# runs collide.
forget
in_tree env MINUS_FLAGS=-left=over ETCD_PORT=1 ETCD_PEER_PORT=2 MINUS_PORT=3 API_PORT=4 MINUS_BIN=/nowhere \
  RUN_NAME=left RUN_ID=left lab/rows.sh 1:clean || { cat "$T/out" >&2; fail "a run with leftovers in the shell failed"; }
[ "$(cat "$tree/runs.txt")" = "$(printf "rows-row1-clean-%s 17500 none $minus none 17500 17502 17501 17503\n" a b)" ] ||
  fail "leftovers of the shell reached a run: $(cat "$tree/runs.txt")"

# For rows 2 to 9 a failed step shows the end of its log, but for run B only its name.
forget
! FAIL_A=row2-break FAIL_B=row3-twin in_tree lab/rows.sh 2:break 3:twin 1:clean ||
  fail "rows.sh passed although two steps failed"
said "row2-break: run A failed"
said "words of judge"
said "row3-twin: run B failed"
said "The log is .lab/rows-raw/row3-twin-[0-9a-f]+-b.log"
! grep -q "words of observe" "$T/out" || { cat "$T/out" >&2; fail "rows.sh printed the log of run B of row 3"; }
grep -q "words of observe" "$tree"/.lab/rows-raw/row3-twin-*-b.log || fail "the log of run B is not where it was said"
forget
! FAIL_B=row1-clean in_tree lab/rows.sh 1:clean || fail "rows.sh passed although run B of row 1 failed"
said "words of observe" # row 1 is public
forget
! REFUSE=row2-break in_tree lab/rows.sh 2:break 2:twin || fail "rows.sh passed although verdict refused one run"
said "refused by the stand-in"
said "accepted by the stand-in"
forget
! NO_VERDICT=row2-break in_tree lab/rows.sh 2:break || fail "rows.sh passed although verdict gave no verdict"
said "row2-break: no verdict was given"
said "the stand-in cannot judge"

# A signal that arrives while the runs are being started stops all of them. The copy sends it to
# itself right before or right after it notes the number of the second run. A run that the signal does
# not reach comes to its end, writes that down, and rows.sh waits for it.
sed 's/^  pids+=(\$!)$/  [ "$i" != "${BEFORE:-}" ] || kill -TERM $$\
&\
  echo "$i" >>launched; [ "$i" != "${AFTER:-}" ] || kill -TERM $$/' "$tree/lab/rows.sh" >"$tree/lab/signalled.sh"
[ "$(grep -c 'kill -TERM \$\$' "$tree/lab/signalled.sh")" -eq 2 ] || fail "rows.sh no longer notes a run where this test looks"
cat >"$tree/lab/run.sh" <<'EOT'
#!/usr/bin/env bash
sleep 10
echo "$RUN_NAME" >>"$(dirname "$0")/../went-on.txt"
EOT
chmod +x "$tree/lab/signalled.sh"
for when in BEFORE AFTER; do
  forget
  rm -f "$tree/launched" "$tree/went-on.txt"
  status=0
  in_tree env "$when=1" lab/signalled.sh 1:clean 2:clean 3:clean 4:clean || status=$?
  [ "$status" -eq 130 ] || { cat "$T/out" >&2; fail "signal $when a run was noted: exit $status, want 130"; }
  [ ! -e "$tree/went-on.txt" ] || fail "signal $when a run was noted: these went on: $(cat "$tree/went-on.txt")"
  [ "$(cat "$tree/launched")" = "$(printf '0\n1')" ] ||
    fail "signal $when a run was noted: more runs were started after it: $(cat "$tree/launched")"
done

# lab/row1.sh from end to end, in seconds: minus and the servers are the real ones.
results=$T/row1
row1() { ROW1_OUT=$results ROW1_NAME=test-row1 PORT_BASE=$ports "$ROOT/lab/row1.sh" "$@"; }
stood_in() { REAL_GO=$real_go PATH="$T/stand-ins:$PATH" ROW1_MINUTES=1 row1 "$@" >"$T/out" 2>&1; }
nothing_collected() { [ -z "$(ls -A "$results" 2>/dev/null)" ] || fail "a failed row1 left $(ls "$results") in its results"; }
rm -rf "$LAB"/test-row1*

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
: >"$T/stand-ins/minus-builds"
stood_in twin || { cat "$T/out" >&2; fail "row1 failed although its one variant was accepted"; }
[ "$(wc -l <"$T/stand-ins/minus-builds")" -eq 1 ] || fail "minus was not built once: $(cat "$T/stand-ins/minus-builds")"
# Each variant ran under its own flag, told to the client as row 1, with the minutes.
ran_as() { # VARIANT FLAG
  local dir part
  dir=$(echo "$results/$1"-*)
  [ "$(cat "$dir/want.json")" = "{\"row\": 1, \"variant\": \"$1\", \"run\": \"${dir##*-}\"}" ] ||
    fail "$1: want.json does not say what this run is"
  for part in a b; do
    [[ $(gzip -dc "$dir/$part/minus.jsonl.gz" | sed -n 1p) == *$2* ]] || fail "$1: run $part did not run with $2"
  done
  [[ $(gzip -dc "$dir/a/saved/result.json.gz") == *"-row 1 -variant $1" ]] || fail "$1: run A is not told row 1 and $1"
  [[ $(gzip -dc "$dir/b/observation.jsonl.gz") == *"-row 1 -variant $1 -minutes 1 "* ]] ||
    fail "$1: the client of run B did not get the row, the variant and the minutes"
}
target='"target":"DELETE:/registry/configmaps/default/ghost"'
ran_as break "$target,\"late_us\":0"
ran_as twin "$target,\"late_us\":2000000"
ran_as clean '"flag":""'
ids=("$results"/*)
[ "$(printf '%s\n' "${ids[@]##*-}" | sort -u | wc -l)" -eq 3 ] || fail "row1 gave two runs the same ID"
rm -rf "$results" "$LAB"/test-row1* # go does not build over a stand-in
free "$ports"
free $((ports + 4))

# The command of row 7 reaches the real lab/etcd.sh of its own run, in both runs.
REAL_GO=$real_go PATH="$T/stand-ins:$PATH" ROWS_NAME=test-rows ROWS_OUT=$T/seven ROWS_MINUTES=1 PORT_BASE=$ports \
  "$ROOT/lab/rows.sh" 7:twin >"$T/out" 2>&1 || { cat "$T/out" >&2; fail "row 7 did not reach lab/etcd.sh"; }
[ "$(cat "$LAB"/test-rows-row7-twin-{a,b}/etcd-2.log | grep -c '"ready to serve client requests"')" -ge 2 ] ||
  fail "lab/etcd.sh of row 7 did not start the etcd of its run again"
rm -rf "$LAB"/test-rows*
free "$ports"

# Stopped half way, row1 must take the servers of every variant with it. A variant that the signal
# does not reach goes on to its end, which with 1 minute comes soon enough for a test. Its shell holds
# the signal back until then, so it never says "run B done": the restart of its API server shows it.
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
for variant in clean twin; do
  [ ! -e "$LAB/test-row1-$variant-b/apiserver-2.log" ] ||
    fail "$variant of a stopped row1 went on to restart its kube-apiserver: the signal did not reach it"
done
free "$ports"
free $((ports + 4))
nothing_collected
rm -rf "$LAB"/test-row1*
