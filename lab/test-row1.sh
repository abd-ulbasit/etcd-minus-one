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
for file in "${whole[@]}"; do
  fresh
  rm "$raw/$file"
  refuses "$file is missing"
done

# lab/row1.sh, as far as it goes without a run of many minutes. Its step "run A" is made to fail by
# a lock, and its step "run B" by 0 minutes, which cmd/observe refuses once the API server is up.
results=$T/row1
row1() { ROW1_OUT=$results ROW1_NAME=test-row1 PORT_BASE=$ports "$ROOT/lab/row1.sh" "$@"; }
nothing_collected() { [ -z "$(ls -A "$results" 2>/dev/null)" ] || fail "a failed row1 left $(ls "$results") in its results"; }
rm -rf "$LAB"/test-row1*
mkdir -p "$LAB/test-row1-break-a.lock"
status=0
ROW1_MINUTES=0 row1 break twin >"$T/out" 2>&1 || status=$?
rmdir "$LAB/test-row1-break-a.lock"
[ "$status" -ne 0 ] || { cat "$T/out" >&2; fail "row1 passed although both its variants failed"; }
said "break: run A failed"
said "twin: run A done"
said "twin: run B failed"
said "minutes 0 is below 1"
said "too short to count"
nothing_collected
grep -q '"variant": "break"' "$LAB"/test-row1-raw/break-*/want.json || fail "no want.json for the failed break"
free "$ports"
free $((ports + 4))

# Stopped half way, row1 must take its servers with it.
# Not through row1 above: $! must be the script itself and not a shell around it.
ROW1_OUT=$results ROW1_NAME=test-row1 ROW1_MINUTES=20 PORT_BASE=$ports "$ROOT/lab/row1.sh" clean >"$T/out" 2>&1 & stopped=$!
while kill -0 "$stopped" 2>/dev/null && ! grep -q . "$LAB/test-row1-clean-b/apiserver.pid" 2>/dev/null; do sleep 0.2; done
kill -0 "$stopped" 2>/dev/null || { cat "$T/out" >&2; fail "row1 ended before its kube-apiserver was up"; }
kill -TERM "$stopped"
status=0
wait "$stopped" || status=$?
[ "$status" -ne 0 ] || fail "a stopped row1 says that all went well"
free "$ports"
nothing_collected
rm -rf "$LAB"/test-row1*
