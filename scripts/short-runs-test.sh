#!/usr/bin/env bash
# Check that scripts/short-runs.sh passes only when "verdict agree" refused nine folders for being
# short and for nothing else, and that .github/workflows/row1.yml is the file that was reviewed.
# The lines of output here are written as internal/agree prints them.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/short-runs-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "short-runs-test.sh: $1" >&2 && failed=1; }

dirs=()
for v in break twin clean; do
  for n in 1 2 3; do dirs+=("runs/$v-$n"); done
done
# short_output: what agree prints for nine short runs.
short_output() {
  local d v
  for d in "${dirs[@]}"; do
    v=${d#runs/} && v=${v%-*}
    echo "$d: $v, name pass, answers yes/yes/yes, healed \"\""
  done
  for d in "${dirs[@]}"; do
    echo "refused: $d: 2m0.104s between the delete and the restart, want 20m0s or more"
    echo "refused: $d: no two history clean-ups about 5 minutes apart between the delete and the restart: 0 successful Compact calls there"
  done
}
short_output >"$tmp/short"

# judge FILE [DIR...]: run the script on this output, with the nine folders unless others are given.
judge() {
  local file=$1
  shift
  [ $# -gt 0 ] || set -- "${dirs[@]}"
  scripts/short-runs.sh "$@" <"$file" >/dev/null 2>&1
}
judge "$tmp/short" || fail "nine short runs were not accepted"

# refused WHAT COMMAND...: COMMAND changes the output of the short runs; the script must then fail.
refused() {
  local what=$1
  shift
  "$@" <"$tmp/short" >"$tmp/changed"
  ! judge "$tmp/changed" || fail "passed $what"
}
# shellcheck disable=SC2329 # refused calls it
more() { cat && echo "$1"; }
refused 'no output' true
refused 'runs that agree accepted' sed '/^refused/d'
refused 'the last words of an accepting agree' more 'the nine runs agree'
refused 'another reason for one folder' more 'refused: runs/twin-2: a twin wants three times yes: question 1 is no: x'
refused 'another reason for no folder' more 'refused: the break runs disagree: runs/break-1: a; runs/break-2: b'
refused 'a reason for a folder that was not given' more 'refused: runs/break-4: 1s between the delete and the restart, want 20m0s or more'
refused 'a reason behind a short one' sed 's|or more$|or more and worse|'
refused 'a run that cannot be measured' more 'refused: runs/break-1: cannot measure the run: it needs the delete of ghost and one restart'
refused 'a folder without the reason for its length' sed '/^refused: runs\/clean-3: 2m/d'
refused 'a folder without the reason for the clean-ups' sed '/^refused: runs\/break-2: no two/d'
refused 'a folder that was not judged' sed 's|^runs/twin-1: twin.*|runs/twin-1: not judged|'
refused 'a folder that has no line of its own' sed '/^runs\/twin-1:/d'
refused 'a line nobody knows' more 'panic: something'
refused 'words behind the reason for the clean-ups' sed 's|calls there$|calls there and worse|'
refused 'a run that wanted another length' sed 's|want 20m0s|want 3m0s|'
# A run of 2 minutes gives one length and no clean-up. Anything else is a fault in the lab.
refused 'a run that restarted at once' sed 's|2m0.104s between|0.3s between|'
refused 'a run that restarted late' sed 's|2m0.104s between|19m0s between|'
refused 'a run of 12 minutes' sed 's|2m0.104s between|12m0.104s between|'
refused 'a run of 3 minutes' sed 's|2m0.104s between|3m0.104s between|'
refused 'a run of hours' sed 's|2m0.104s between|1h2m0.104s between|'
refused 'a run with one clean-up' sed 's|: 0 successful Compact|: 1 successful Compact|'
refused 'a run with clean-ups' sed 's|: 0 successful Compact|: 7 successful Compact|'
refused 'a run with ten clean-ups' sed 's|: 0 successful Compact|: 10 successful Compact|'
# Eight folders, though the output is right for them, and a folder given twice in place of another.
sed '/runs\/clean-3/d' "$tmp/short" >"$tmp/eight"
! judge "$tmp/eight" "${dirs[@]:0:8}" || fail 'passed eight folders'
! judge "$tmp/eight" "${dirs[@]:0:8}" runs/break-1 || fail 'passed a folder given twice'
! judge "$tmp/short" "${dirs[@]}" runs/more-1 || fail 'passed ten folders'

# The lines above are only as good as these: the words that internal/agree prints.
# words FILE...: the words this script relies on that are not in the files.
words() {
  local w
  for w in '%s: %s between the delete and the restart, want %s or more' \
    '%s: no two history clean-ups about 5 minutes apart between the delete and the restart: ' \
    '%d successful Compact calls there' '%s: not judged\n' 'refused: %s\n' '%s: %s, %s\n'; do
    grep -qF -- "$w" "$@" || echo "$w"
  done
}
agree=(internal/agree/nine.go internal/agree/print.go)
[ -z "$(words "${agree[@]}")" ] || fail "internal/agree no longer says: $(words "${agree[@]}")"
cat "${agree[@]}" | sed 's/or more/at least/' >"$tmp/agree.go"
[ -n "$(words "$tmp/agree.go")" ] || fail 'a change of the words of internal/agree was not seen'

# What the workflow does cannot be run here. So the whole of it, without comments, blank lines and
# the versions of the actions (dependabot changes those), must be the copy beside this script.
workflow=.github/workflows/row1.yml
want=$(cat scripts/short-runs-row1.yml)
plain() { grep -vE '^ *(#|$)' "$1" | sed -E 's/@[0-9a-f]{40} *#.*$/@PINNED/'; }
[ "$(plain "$workflow")" = "$want" ] ||
  { fail 'row1.yml is not scripts/short-runs-row1.yml (< expected, > in the file):' && diff <(echo "$want") <(plain "$workflow") >&2 || true; }
# plant COMMAND...: COMMAND changes the workflow from standard input, and that must be seen.
plant() {
  "$@" <"$workflow" >"$tmp/row1.yml"
  ! cmp -s "$workflow" "$tmp/row1.yml" || fail "line ${BASH_LINENO[0]}: the plant changed nothing"
  [ "$(plain "$tmp/row1.yml")" != "$want" ] || fail "line ${BASH_LINENO[0]}: a planted mistake in row1.yml was not seen"
}
# shellcheck disable=SC2016 # the dollar is meant as it stands
plant sed 's| \|\| \[ "$REF" = refs/heads/main \]| \|\| true|'
plant sed "s/'2' || '20'/'2' || '2'/"
plant sed 's/n: \[1, 2, 3\]/n: [1, 2]/'
plant sed 's/fail-fast: false/fail-fast: true/'
plant sed 's/ || status=\$?$/ || true/'
plant sed 's/&& 1 || 5 }}$/\&\& 5 || 5 }}/'
plant sed 's/^  cancel-in-progress: .*/  cancel-in-progress: true/'
plant sed "s/'row1-short-not-evidence'/'row1-nine-runs'/"
plant awk '{ print } /persist-credentials: false/ { print "          ref: other-branch" }'
plant awk '{ print } /^  pull_request:$/ { print "    types: [labeled]" }'
plant sed 's/if-no-files-found: error/if-no-files-found: ignore/'
plant sed 's|go build -o .lab/bin/ ./cmd/verdict$|& \|\| true|'
plant sed 's|lab/fetch.sh rules$|& \|\| true|'
plant sed '/name: row1-refused-/,/include-hidden/ s|path: .lab/row1/$|path: .lab/rows/|'
plant sed "s/ && steps.scrub.outcome == 'success'//"

# The two guards of the workflow are one line of shell each, so they can be run.
# guard WORD EVENT REF ATTEMPT: run the guard that names WORD.
guard() {
  local script
  script=$(sed -n "s/^ *run: '\(.*\"\$$1\".*\)'\$/\1/p" "$workflow")
  [ -n "$script" ] || return 2
  EVENT=$2 REF=$3 ATTEMPT=$4 bash -c "$script" >/dev/null 2>&1
}
# must STATUS WORD EVENT REF ATTEMPT
must() {
  local want_status=$1 status=0
  shift
  guard "$@" || status=$?
  [ "$status" -eq "$want_status" ] || fail "line ${BASH_LINENO[0]}: the guard of $1 ended with $status, not $want_status"
}
must 0 REF workflow_dispatch refs/heads/main 1
must 1 REF workflow_dispatch refs/heads/other 1
must 0 ATTEMPT workflow_dispatch refs/heads/main 1
must 1 ATTEMPT workflow_dispatch refs/heads/main 2
must 0 ATTEMPT pull_request refs/pull/1/merge 2
exit $failed
