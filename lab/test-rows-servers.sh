#!/usr/bin/env bash
# Check lab/rows.sh on the real minus and the real servers. lab/test.sh sources this after
# lab/test-rows.sh, whose stand-ins it uses.
#
# It exists because stand-ins cannot say whether a run has its flag, whether row 7 reaches its etcd, or
# whether a stopped run takes its servers with it. If it were wrong, a break could run without its
# flag and look like a fix, or a server could be left on a port for the next run to talk to.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh and lab/test-rows.sh

# Row 1 from end to end, in seconds: minus and the servers are the real ones.
results=$T/row1
# row1 VARIANT...: these runs of row 1.
row1() { ROWS_OUT=$results ROWS_NAME=test-row1 PORT_BASE=$ports "$ROOT/lab/rows.sh" "${@/#/1:}"; }
stood_in() { REAL_GO=$real_go PATH="$T/stand-ins:$PATH" ROWS_MINUTES=1 row1 "$@" >"$T/out" 2>&1; }
nothing_collected() { [ -z "$(ls -A "$results" 2>/dev/null)" ] || fail "a failed row 1 left $(ls "$results") in its results"; }
rm -rf "$LAB"/test-row1*

# A step that fails collects nothing, even when all its files are there, and does not stop the other.
! FAIL_A=row1-break FAIL_B=row1-twin stood_in break twin || { cat "$T/out" >&2; fail "row1 passed although both its variants failed"; }
said "row1-break: run A failed"
said "row1-twin: run A done"
said "row1-twin: run B failed"
said "too short to count"
nothing_collected
grep -q '"variant": "break"' "$LAB"/test-row1-raw/row1-break-*/want.json || fail "no want.json for the failed break"

# One refusal is enough for an error, also when the variant after it is accepted.
! REFUSE=row1-break stood_in break clean || { cat "$T/out" >&2; fail "row1 passed although verdict refused the break"; }
said "refused by the stand-in"
said "accepted by the stand-in"
: >"$T/stand-ins/minus-builds"
stood_in twin || { cat "$T/out" >&2; fail "row1 failed although its one variant was accepted"; }
[ "$(wc -l <"$T/stand-ins/minus-builds")" -eq 1 ] || fail "minus was not built once: $(cat "$T/stand-ins/minus-builds")"
# Each variant ran under its own flag, told to the client as row 1, with the minutes.
ran_as() { # VARIANT FLAG
  local dir part
  dir=$(echo "$results/row1-$1"-*)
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
ROWS_OUT=$results ROWS_NAME=test-row1 ROWS_MINUTES=1 PORT_BASE=$ports "$ROOT/lab/rows.sh" 1:clean 1:twin >"$T/out" 2>&1 & stopped=$!
for variant in clean twin; do
  while kill -0 "$stopped" 2>/dev/null && ! grep -q . "$LAB/test-row1-row1-$variant-b/apiserver.pid" 2>/dev/null; do sleep 0.2; done
done
kill -0 "$stopped" 2>/dev/null || { cat "$T/out" >&2; fail "row1 ended before its kube-apiservers were up"; }
kill -TERM "$stopped"
status=0
wait "$stopped" || status=$?
[ "$status" -ne 0 ] || fail "a stopped row1 says that all went well"
said "lab/rows.sh: stopped by a signal, nothing collected from the unfinished variants, files are in .lab/test-row1-raw"
! grep -q "run B done" "$T/out" || { cat "$T/out" >&2; fail "a variant of a stopped row1 went on to its end"; }
for variant in clean twin; do
  [ ! -e "$LAB/test-row1-row1-$variant-b/apiserver-2.log" ] ||
    fail "$variant of a stopped row1 went on to restart its kube-apiserver: the signal did not reach it"
done
free "$ports"
free $((ports + 4))
nothing_collected
rm -rf "$LAB"/test-row1*
