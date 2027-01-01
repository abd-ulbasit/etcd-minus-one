#!/usr/bin/env bash
# Check what stands between a run of .github/workflows/rows.yml and its evidence:
# scripts/short-runs.sh, which passes only when "verdict agree" refused nine folders for being short
# and for nothing else, scripts/agree-rows.sh, which asks agree about every row, and the workflow,
# which must be the file that was reviewed. The lines of output here are written as internal/agree
# prints them.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/short-runs-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "short-runs-test.sh: $1" >&2 && failed=1; }

# folders ROW: the nine folders of the row.
folders() {
  local v n
  dirs=()
  for v in break twin clean; do
    for n in 1 2 3; do dirs+=("runs/row$1-$v-$n"); done
  done
}
# short_output ROW CHANGE CLEANUPS: what agree writes for nine short runs. CLEANUPS are the counts of
# clean-ups that a quick run of the row may have, one after another for the nine folders.
short_output() {
  local d v i=0 counts
  read -r -a counts <<<"$3"
  folders "$1"
  for d in "${dirs[@]}"; do
    v=${d#runs/row?-} && v=${v%-*}
    echo "$d: $v, name pass, answers yes/yes/yes, healed \"\""
  done
  for d in "${dirs[@]}"; do
    echo "refused: $d: 2m0.104s between the $2 and the restart, want 20m0s or more"
    echo "refused: $d: no two history clean-ups about 5 minutes apart between the $2 and the restart: ${counts[i % ${#counts[@]}]} successful Compact calls there"
    i=$((i + 1))
  done
}

# judge ROW FILE [DIR...]: run the script on this output, with the nine folders unless others are given.
judge() {
  local row=$1 file=$2
  shift 2
  [ $# -gt 0 ] || { folders "$row" && set -- "${dirs[@]}"; }
  scripts/short-runs.sh "$row" "$file" "$@" >"$tmp/said" 2>&1
}
changes=(delete update create create update create create update update)
for row in 1 2 3 4 5 6 7 8 9; do
  # Row 9 keeps the 5 minutes, so it sees no clean-up.
  may='4 5 6 7' && [ "$row" != 9 ] || may=0
  short_output "$row" "${changes[row - 1]}" "$may" >"$tmp/short$row"
  judge "$row" "$tmp/short$row" || fail "nine short runs of row $row were not accepted: $(cat "$tmp/said")"
  # The change of another row is a fault: a folder was judged as of the wrong row.
  other=create && [ "${changes[row - 1]}" != create ] || other=update
  short_output "$row" "$other" "$may" >"$tmp/changed"
  ! judge "$row" "$tmp/changed" || fail "row $row passed with runs that changed ghost by a $other"
done

# refused WHAT COMMAND...: COMMAND changes the output of the short runs of row 2; the script must then fail.
refused() {
  local what=$1
  shift
  "$@" <"$tmp/short2" >"$tmp/changed"
  ! cmp -s "$tmp/short2" "$tmp/changed" || fail "line ${BASH_LINENO[0]}: the plant changed nothing"
  ! judge 2 "$tmp/changed" || fail "passed $what"
}
# shellcheck disable=SC2329 # refused calls it
more() { cat && echo "$1"; }
refused 'no output' true
grep -q 'wrote nothing into' "$tmp/said" || fail "did not say that the file is empty: $(cat "$tmp/said")"
refused 'runs that agree accepted' sed '/^refused/d'
refused 'the last words of an accepting agree' more 'the nine runs agree'
refused 'another reason for one folder' more 'refused: runs/row2-twin-2: a twin wants three times yes: question 1 is no: x'
refused 'another reason for no folder' more 'refused: the break runs disagree: runs/row2-break-1: a; runs/row2-break-2: b'
refused 'a reason for a folder that was not given' more 'refused: runs/row2-break-4: 2m1s between the update and the restart, want 20m0s or more'
refused 'a reason behind a short one' sed 's|or more$|or more and worse|'
refused 'a run that cannot be measured' more 'refused: runs/row2-break-1: cannot measure the run: it needs the change of ghost and one restart'
refused 'a folder without the reason for its length' sed '/^refused: runs\/row2-clean-3: 2m/d'
refused 'a folder without the reason for the clean-ups' sed '/^refused: runs\/row2-break-2: no two/d'
refused 'a folder that was not judged' sed 's|^runs/row2-twin-1: twin.*|runs/row2-twin-1: not judged|'
refused 'a folder that has no line of its own' sed '/^runs\/row2-twin-1:/d'
refused 'a line nobody knows' more 'panic: something'
refused 'an unknown line before the verdict' awk 'NR == 1 { print "  []model.PersistedEvent{" } { print }'
refused 'words behind the reason for the clean-ups' sed 's|calls there$|calls there and worse|'
refused 'a run that wanted another length' sed 's|want 20m0s|want 3m0s|'
# A run of 2 minutes gives one length and a few clean-ups. Anything else is a fault in the lab.
refused 'a run that restarted at once' sed 's|2m0.104s between|0.3s between|'
refused 'a run that restarted late' sed 's|2m0.104s between|19m0s between|'
refused 'a run of 12 minutes' sed 's|2m0.104s between|12m0.104s between|'
refused 'a run of 3 minutes' sed 's|2m0.104s between|3m0.104s between|'
refused 'a run of hours' sed 's|2m0.104s between|1h2m0.104s between|'
refused 'a quick run with no clean-up' sed 's|: [4-7] successful Compact|: 0 successful Compact|'
refused 'a run with too few clean-ups' sed 's|: 4 successful Compact|: 3 successful Compact|'
refused 'a run with too many clean-ups' sed 's|: 7 successful Compact|: 8 successful Compact|'
refused 'a run with many clean-ups' sed 's|: 4 successful Compact|: 40 successful Compact|'
sed 's|: 0 successful|: 5 successful|' "$tmp/short9" >"$tmp/changed"
! judge 9 "$tmp/changed" || fail 'passed row 9 with clean-ups, which keeps 5 minutes'
# Eight folders, though the output is right for them, and a folder given twice in place of another.
folders 2
sed '/runs\/row2-clean-3/d' "$tmp/short2" >"$tmp/eight"
! judge 2 "$tmp/eight" "${dirs[@]:0:8}" || fail 'passed eight folders'
! judge 2 "$tmp/eight" "${dirs[@]:0:8}" runs/row2-break-1 || fail 'passed a folder given twice'
! judge 2 "$tmp/short2" "${dirs[@]}" runs/row2-more-1 || fail 'passed ten folders'
! judge 10 "$tmp/short2" "${dirs[@]}" || fail 'passed a row that is not there'
! judge 2 "$tmp/nowhere" || fail 'passed a file that is not there'
# What agree says of rows 2 to 9 must not reach the log: only where to read it.
{ cat "$tmp/short2" && echo 'refused: runs/row2-twin-1: question 1 is no: SECRET'; } >"$tmp/changed"
! judge 2 "$tmp/changed" || fail 'passed an answer'
! grep -q SECRET "$tmp/said" || fail "printed a line of the file: $(cat "$tmp/said")"
grep -qF "$tmp/changed line $(wc -l <"$tmp/changed" | tr -d ' ')" "$tmp/said" ||
  fail "did not name the file and the line: $(cat "$tmp/said")"

# The lines above are only as good as these: the words that internal/agree prints.
# words FILE...: the words this script relies on that are not in the files.
words() {
  local w
  for w in '%s: %s between the %s and the restart, want %s or more' \
    '%s: no two history clean-ups about 5 minutes apart between the %s and the restart: ' \
    '%d successful Compact calls there' '%s: not judged\n' 'refused: %s\n' '%s: %s, %s\n'; do
    grep -qF -- "$w" "$@" || echo "$w"
  done
}
agree=(internal/agree/nine.go internal/agree/print.go)
[ -z "$(words "${agree[@]}")" ] || fail "internal/agree no longer says: $(words "${agree[@]}")"
cat "${agree[@]}" | sed 's/or more/at least/' >"$tmp/agree.go"
[ -n "$(words "$tmp/agree.go")" ] || fail 'a change of the words of internal/agree was not seen'

# shellcheck source=scripts/short-runs-test-rows.sh
source scripts/short-runs-test-rows.sh # agree-rows.sh and rows.yml
exit $failed
