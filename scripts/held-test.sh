#!/usr/bin/env bash
# Check scripts/held.sh: the times it prints are what the logs of minus say, of twins only, and it does
# not pass when there is nothing to read.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/held-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "held-test.sh: $1" >&2 && failed=1; }

# run_folder NAME ROW VARIANT: a run whose two logs of minus are what standard input holds.
run_folder() {
  local dir=$tmp/$1
  mkdir -p "$dir/a" "$dir/b"
  printf '{"row": %s, "variant": "%s", "run": "x"}\n' "$2" "$3" >"$dir/want.json"
  gzip -c >"$dir/a/minus.jsonl.gz"
  cp "$dir/a/minus.jsonl.gz" "$dir/b/minus.jsonl.gz"
}
message() { # T_IN T_OUT DID
  echo "{\"kind\":\"message\",\"stream\":1,\"dir\":\"response\",\"pos\":1,\"t_in\":$1,\"t_out\":$2,\"did\":\"$3\"}"
}
# Times as large as the real ones: microseconds since 1970. A message that was not held, and one that
# was held and never sent, give no time. The last line is the end of a stream, as in row 8.
{
  message 1798099029000000 1798099031000400 held
  message 1798099029000000 1798099031500000 held
  message 1798099029000000 1798099039000000 ""
  message 1798099029000000 0 held
  echo '{"kind":"close","stream":2,"status":"OK","t":1798099033750000,"t_in":1798099031000000,"status_in":"OK","did":"held","compacted":false}'
} | run_folder twin 8 twin
message 1 9000001 held | run_folder break 2 break
echo '{"kind":"run"}' | run_folder none 7 twin

got=$(scripts/held.sh "$tmp/break" "$tmp/twin" "$tmp/none")
want='row 8 twin, run a: 3 held, from 2.000 to 2.750 s, 1 never sent
row 8 twin, run b: 3 held, from 2.000 to 2.750 s, 1 never sent
row 7 twin, run a: nothing held
row 7 twin, run b: nothing held'
[ "$got" = "$want" ] || { fail 'not the expected times (< expected, > printed):' && diff <(echo "$want") <(echo "$got") >&2 || true; }

# Run folders of row 1 written by the writers of the Go packages, so that the script also reads logs that
# the real writer made. In each log of a twin one message was held, for 2.1 seconds. Three twins with two
# runs each. A test of package agree makes them. The logs of minus are packed as lab/collect.sh leaves them.
MADE_RUNS=$tmp/made MADE_ROW=1 go test -p 2 -trimpath -count=1 -tags madeevidence -run '^TestWriteMadeRuns$' \
  ./internal/agree >"$tmp/go.out" 2>&1 || { cat "$tmp/go.out" >&2 && exit 1; }
gzip "$tmp"/made/*/a/minus.jsonl "$tmp"/made/*/b/minus.jsonl
got=$(scripts/held.sh "$tmp"/made/*-*)
[ "$(grep -cxE 'row 1 twin, run [ab]: 1 held, from 2\.100 to 2\.100 s' <<<"$got")" -eq 6 ] &&
  [ "$(wc -l <<<"$got")" -eq 6 ] || fail "the made twins of row 1: $got"

# Nothing to look at, or a file that is not there, is no pass.
! scripts/held.sh >/dev/null 2>&1 || fail 'passed with no folder'
! scripts/held.sh "$tmp/break" >/dev/null 2>&1 || fail 'passed with no twin among the folders'
! scripts/held.sh "$tmp/nowhere" >/dev/null 2>&1 || fail 'passed a folder that is not there'
! scripts/held.sh '.lab/nothing/*' >/dev/null 2>&1 || fail 'passed a pattern that found nothing'
rm "$tmp/twin/b/minus.jsonl.gz"
! scripts/held.sh "$tmp/twin" >/dev/null 2>&1 || fail 'passed a twin without the log of run B'
echo 'not gzip' >"$tmp/twin/b/minus.jsonl.gz"
! scripts/held.sh "$tmp/twin" >/dev/null 2>&1 || fail 'passed a log that cannot be read'
exit $failed
