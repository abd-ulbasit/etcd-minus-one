#!/usr/bin/env bash
# Check scripts/agree-rows.sh and .github/workflows/rows.yml. scripts/short-runs-test.sh sources this
# and lends it "fail", short_output, folders, changes and tmp.
#
# It exists so that no file grows too long. If it were wrong, evidence could be made from another
# branch, from a second attempt, with a row left out, or with runs of 2 minutes.
# shellcheck disable=SC2154 # the variables are those of scripts/short-runs-test.sh

# agree-rows.sh in a tree of its own, with a verdict that writes what it was asked and ends as told.
tree=$tmp/tree
mkdir -p "$tree/scripts" "$tree/.lab/bin" "$tree/.lab/kube-prometheus-stack-1"
cp scripts/agree-rows.sh scripts/short-runs.sh "$tree/scripts/"
cat >"$tree/.lab/bin/verdict" <<'EOT'
#!/usr/bin/env bash
# verdict agree -rules DIR -o FILE ROW DIR...
[ "$1 $2 $4" = "agree -rules -o" ] && [ -d "$3" ] || exit 2
file=$5 row=$6
echo "$*" >>asked.txt
echo "STDERR of row $row" >&2
if [ -e "output$row" ]; then sed "s|runs/|$(dirname "$file")/runs/|g" "output$row" >"$file"; else echo "ANSWERS of row $row" >"$file"; fi
[ "$row" = 1 ] || echo "row $row, all variants: see $file"
status=$(cat "status$row" 2>/dev/null || cat status)
exit "$status"
EOT
chmod +x "$tree/.lab/bin/verdict"
for row in 1 2 3 4 5 6 7 8 9; do
  folders "$row"
  for d in "${dirs[@]}"; do mkdir -p "$tree/all/$d"; done
done
# agree EVENT STATUS: run the script, with a verdict that ends with STATUS unless status<ROW> says else.
agree() {
  rm -f "$tree/asked.txt"
  echo "$2" >"$tree/status"
  (cd "$tree" && scripts/agree-rows.sh "$1" all) >"$tmp/said" 2>&1
}
# every_row: verdict was asked about each row once, with its nine folders.
every_row() {
  local row
  for row in 1 2 3 4 5 6 7 8 9; do
    [ "$(grep -cE " -o all/row$row.txt $row( all/runs/row$row-[a-z]+-[0-9]){9}\$" "$tree/asked.txt")" = 1 ] || return 1
  done
  [ "$(wc -l <"$tree/asked.txt")" -eq 9 ]
}

agree workflow_dispatch 0 || fail "nine rows that agree were not accepted: $(cat "$tmp/said")"
every_row || fail "not every row was judged: $(cat "$tree/asked.txt")"
grep -q 'ANSWERS of row 1$' "$tmp/said" || fail 'the verdict on row 1, which is public, was not printed'
! grep -qE 'ANSWERS of row [2-9]' "$tmp/said" || fail 'the verdict on a row of 2 to 9 was printed'
# What verdict says on standard error stays with the files: the log is public.
! grep -q 'STDERR of row' "$tmp/said" || fail 'what verdict said on standard error was printed'
for row in 1 2 3 4 5 6 7 8 9; do
  grep -qx "STDERR of row $row" "$tree/all/row$row.stderr" || fail "standard error of row $row is not in its file"
done
for row in 2 5 9; do
  echo 1 >"$tree/status$row"
  ! agree workflow_dispatch 0 || fail "passed although row $row was refused"
  every_row || fail "a refusal of row $row stopped the other rows"
  ! grep -qE 'ANSWERS of row [2-9]' "$tmp/said" || fail 'the verdict on a refused row was printed'
  rm "$tree/status$row"
done
! agree workflow_dispatch 2 || fail 'passed although verdict judged nothing'
! grep -q 'STDERR of row' "$tmp/said" || fail 'what verdict said on standard error was printed when it judged nothing'

# On a pull request every row must be refused, and only for being short.
for row in 1 2 3 4 5 6 7 8 9; do
  counts=5 && [ "$row" != 9 ] || counts=0
  short_output "$row" "${changes[row - 1]}" "$counts" >"$tree/output$row"
done
agree pull_request 1 || fail "short runs were not accepted on a pull request: $(cat "$tmp/said")"
every_row || fail "not every row was judged: $(cat "$tree/asked.txt")"
# Here, where short-runs.sh would accept the output: only the event can fail it.
! agree push 1 || fail 'passed refused runs of an event that is no pull request'
! agree pull_request 0 || fail 'passed short runs that agree accepted'
! agree pull_request 2 || fail 'passed although verdict judged nothing'
for row in 1 6 9; do
  cp "$tree/output$row" "$tmp/kept"
  echo "refused: runs/row$row-twin-1: a twin wants three times yes" >>"$tree/output$row"
  ! agree pull_request 1 || fail "passed although row $row had a refusal that is not of shortness"
  every_row || fail "row $row stopped the other rows"
  cp "$tmp/kept" "$tree/output$row"
done
echo 0 >"$tree/status7"
! agree pull_request 1 || fail 'passed although agree accepted one row of short runs'
rm "$tree/status7"
# A row with no folders has nothing to be refused for, and must not pass for that.
rm -rf "$tree/all/runs/"row4-*
! agree pull_request 1 || fail 'passed a row without folders'

# What the workflow does cannot be run here. So the whole of it, without comments, blank lines and
# the versions of the actions (dependabot changes those), must be the copy beside this script.
workflow=.github/workflows/rows.yml
want=$(cat scripts/short-runs-rows.yml)
plain() { grep -vE '^ *(#|$)' "$1" | sed -E 's/@[0-9a-f]{40} *#.*$/@PINNED/'; }
[ "$(plain "$workflow")" = "$want" ] ||
  { fail 'rows.yml is not scripts/short-runs-rows.yml (< expected, > in the file):' && diff <(echo "$want") <(plain "$workflow") >&2 || true; }
# plant COMMAND...: COMMAND changes the workflow from standard input, and that must be seen.
plant() {
  "$@" <"$workflow" >"$tmp/rows.yml"
  ! cmp -s "$workflow" "$tmp/rows.yml" || fail "line ${BASH_LINENO[0]}: the plant changed nothing"
  [ "$(plain "$tmp/rows.yml")" != "$want" ] || fail "line ${BASH_LINENO[0]}: a planted mistake in rows.yml was not seen"
}
# shellcheck disable=SC2016 # the dollar is meant as it stands
plant sed 's| \|\| \[ "$REF" = refs/heads/main \]| \|\| true|'
# shellcheck disable=SC2016
plant sed 's/\[ "$ATTEMPT" = 1 \]/true/'
plant sed "s/'2' || '20'/'2' || '2'/"
plant sed "s/'1' || ''/'1' || '1'/"
plant sed 's/{1\.\.9}/{1..8}/'
plant sed 's/{break,twin,clean}/{break,twin}/'
plant sed 's/repeat: \[1, 2, 3\]/repeat: [1, 2]/'
plant sed 's/fail-fast: false/fail-fast: true/'
# shellcheck disable=SC2016
plant sed 's/agree-rows.sh "$EVENT" .lab\/all$/& || true/'
plant sed 's/&& 1 || 3 }}$/\&\& 3 || 3 }}/'
plant sed 's/^  cancel-in-progress: .*/  cancel-in-progress: true/'
plant sed "s/'rows-short-not-evidence'/'rows-81-runs'/"
plant awk '{ print } /persist-credentials: false/ { print "          ref: other-branch" }'
plant awk '{ print } /^  pull_request:$/ { print "    types: [labeled]" }'
plant sed 's/if-no-files-found: error/if-no-files-found: ignore/'
plant sed 's|go build -o .lab/bin/ ./cmd/verdict$|& \|\| true|'
plant sed 's|lab/fetch.sh rules$|& \|\| true|'
plant sed '/^            \.lab\/rows-verdicts\/$/d'
plant sed 's/ \&\& steps.scrub.outcome == .success.//'
plant sed 's| .lab/rows-verdicts .lab| .lab|'
plant sed '/name: rows-runs-/,/include-hidden/ s|path: .lab/rows/$|path: .lab/rows-bin/|'
plant sed 's|scripts/held.sh .lab/rows/\*$|true|'
# Without its limit a verdict that hangs takes the upload of the verdict files with it.
plant sed '/timeout-minutes: 25$/d'

# The numbers of the machine are wanted most when no run was collected, and then held.sh fails. So
# the step is run as GitHub runs it, with bash -e, in the tree, which has no .lab/rows.
step=$(awk '/^        run: \|$/ { block = ""; inside = 1; next }
  inside && /^          / { block = block substr($0, 11) "\n"; next }
  inside { inside = 0; if (block ~ /held\.sh/) printf "%s", block }' "$workflow")
cp scripts/held.sh "$tree/scripts/"
status=0
(cd "$tree" && bash -ec "free() { echo FREE; }; df() { echo DF; }; $step") >"$tmp/said" 2>&1 || status=$?
if [ "$status" -eq 0 ] || ! grep -qx FREE "$tmp/said" || ! grep -qx DF "$tmp/said"; then
  fail "with no run collected, the step did not print the memory and disk and fail: $(cat "$tmp/said")"
fi

# The pairs of the workflow are what bash makes of one line, so it can be run: 27 runs, each row
# with each variant.
line=$(sed -n 's/^        run: \(lab\/rows.sh .*\)$/\1/p' "$workflow")
all=$(for row in 1 2 3 4 5 6 7 8 9; do printf '%s\n' "$row:break" "$row:twin" "$row:clean"; done)
[ "$(bash -c "printf '%s\n' ${line#lab/rows.sh }")" = "$all" ] || fail "rows.yml does not run every row and variant: $line"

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
