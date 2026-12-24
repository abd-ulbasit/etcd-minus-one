#!/usr/bin/env bash
# Check that scripts/short-runs.sh passes only when "verdict agree" refused nine folders for being
# short and for nothing else, and that .github/workflows/row1.yml still has the lines that matter.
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
# Eight folders, though the output is right for them, and a folder given twice in place of another.
sed '/runs\/clean-3/d' "$tmp/short" >"$tmp/eight"
! judge "$tmp/eight" "${dirs[@]:0:8}" || fail 'passed eight folders'
! judge "$tmp/eight" "${dirs[@]:0:8}" runs/break-1 || fail 'passed a folder given twice'
! judge "$tmp/short" "${dirs[@]}" runs/more-1 || fail 'passed ten folders'

# What the workflow does cannot be run here, so these lines of it must be exactly these.
want=$(
  cat <<'END'
  workflow_dispatch:
  pull_request:
    paths:
      - .github/workflows/row1.yml
      - lab/apiserver.sh
      - lab/certs.sh
      - lab/collect.sh
      - lab/env.sh
      - lab/fetch.sh
      - lab/row1.sh
      - lab/run.sh
      - scripts/short-runs.sh
          EVENT: ${{ github.event_name }}
          REF: ${{ github.ref }}
        run: '[ "$EVENT" != workflow_dispatch ] || [ "$REF" = refs/heads/main ] || { echo "evidence runs are made on main only, not on $REF" >&2; exit 1; }'
    needs: ref
    timeout-minutes: 40
      fail-fast: false
      max-parallel: 5
        variant: [break, twin, clean]
        n: [1, 2, 3]
        timeout-minutes: 35
          VARIANT: ${{ matrix.variant }}
          ROW1_MINUTES: ${{ github.event_name == 'pull_request' && '2' || '20' }}
        run: lab/row1.sh "$VARIANT"
        if: success()
          name: row1-run-${{ matrix.variant }}-${{ matrix.n }}
        if: failure()
          name: row1-refused-${{ matrix.variant }}-${{ matrix.n }}
        if: failure()
          name: row1-raw-${{ matrix.variant }}-${{ matrix.n }}
    needs: run
    if: ${{ !cancelled() && needs.run.result != 'skipped' }}
          pattern: row1-{run,refused}-*
          EVENT: ${{ github.event_name }}
          status=0
          .lab/bin/verdict agree -rules .lab/kube-prometheus-stack-* .lab/nine/runs/* >.lab/nine/table.txt 2>.lab/nine/stderr.log || status=$?
          cat .lab/nine/table.txt
          if [ "$EVENT" != pull_request ]; then exit "$status"; fi
          [ "$status" -eq 1 ] || { echo "verdict agree ended with $status, not with a refusal" >&2; exit 1; }
          scripts/short-runs.sh .lab/nine/runs/* <.lab/nine/table.txt
        if: ${{ !cancelled() }}
          retention-days: 90
END
)
# lines FILE: the lines of the workflow that decide what runs, what is judged and what is kept.
lines() {
  local key='EVENT|REF|VARIANT|ROW1_MINUTES|needs|if|fail-fast|max-parallel|variant|n|timeout-minutes|pattern|retention-days'
  grep -E "^ *(- )?($key|continue-on-error|exclude|include):|^  (workflow_dispatch|pull_request|push|schedule):|concurrency:|paths|^      - (lab|scripts|[.]github)/|run: .*(row1|refs/heads)|name: row1-(run|refused|raw)-|status|short-runs|cat [.]lab" "$1" |
    grep -vE '^ *#|timeout-minutes: (5|10)$'
}
workflow=.github/workflows/row1.yml
got=$(lines "$workflow") || got=''
[ "$got" = "$want" ] || { fail 'row1.yml: not the expected lines (< expected, > in the file):' && diff <(echo "$want") <(echo "$got") >&2 || true; }
# plant COMMAND...: COMMAND changes the workflow from standard input, and that must be seen.
plant() {
  "$@" <"$workflow" >"$tmp/row1.yml"
  [ "$(lines "$tmp/row1.yml")" != "$want" ] || fail "line ${BASH_LINENO[0]}: a planted mistake in row1.yml was not seen"
}
# shellcheck disable=SC2016 # the dollar is meant as it stands
plant sed 's| \|\| \[ "$REF" = refs/heads/main \]| \|\| true|'
plant sed "s/'2' || '20'/'2' || '2'/"
plant sed 's/n: \[1, 2, 3\]/n: [1, 2]/'
plant sed 's/fail-fast: false/fail-fast: true/'
plant sed 's/ \|\| status=\$?$/ || true/'
plant sed 's/^      max-parallel: 5$/      max-parallel: 9/'
plant awk '{ print } /^permissions:/ { print "concurrency:\n  group: row1" }'
exit $failed
