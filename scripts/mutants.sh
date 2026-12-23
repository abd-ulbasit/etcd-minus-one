#!/usr/bin/env bash
# Change the code that decides a verdict one line at a time. A test must fail each time.
# Usage: scripts/mutants.sh [all | part I N | fuzz | NAME...]
# NAME is a folder under internal/. "part I N" runs every Nth package, starting at the Ith, so that CI
# can share the work and the package list stays here.
#
# A mutant that no test kills needs a line in scripts/mutants-allowed.txt. Anything that keeps the run
# from being trusted fails too: it must never look like "no survivors".
set -euo pipefail

# The order decides which part of the CI job a package is in. agree takes much longer than the others, and
# stands where its part has the three quick ones.
packages=(record breaks storejudge follow fired noticed questions agree)
fuzzed=(record breaks)

gremlins_version=v0.6.0
# The test run of a mutant may take this many times the test run of the unchanged package.
timeout_coefficient=15
# The same limit for the mutants this script runs itself. go test counts only the test, not the build.
rerun_timeout=${MUTANTS_TIMEOUT:-60s}
fuzz_time=30s
# Without -fuzzminimizetime 1x, Go spends its time shrinking inputs and tries almost nothing. A run
# under this many inputs did not really fuzz.
min_execs=10000
# Every mutator gremlins has. Some are off by default, and a config file could turn others off.
mutators=(arithmetic-base conditionals-boundary conditionals-negation increment-decrement
  invert-assignments invert-bitwise invert-bwassign invert-logical invert-loopctrl invert-negatives
  remove-self-assignments)

root=$(cd "$(dirname "$0")/.." && pwd)
allowed=$root/scripts/mutants-allowed.txt
tmp=$(mktemp -d "${TMPDIR:-/tmp}/mutants.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
# Its own build cache: every mutant adds to it, and it goes away with the run. mutants-test.sh shares
# one between its many runs.
export GOCACHE=${MUTANTS_GOCACHE:-$tmp/cache} GOBIN=$tmp/bin
# A cached test result would make gremlins measure a time near zero, and then every mutant times out.
export GOFLAGS="${GOFLAGS:-} -count=1"

say() { echo "mutants.sh: $*" >&2; }
die() { say "$@"; exit 1; }

# The list must be sound before anything runs: a line that matches nothing for a silly reason would
# only be noticed after many minutes.
check_allowed() {
  [ -f "$allowed" ] || die "missing $allowed"
  awk -F'\t' '
    /^#/ || /^$/ { next }
    NF != 6 { print "line " NR ": want six fields with tabs between them"; bad = 1; next }
    $3 != "lived" && $3 != "timed out" { print "line " NR ": kind " $3; bad = 1 }
    $6 ~ /^[ ]*$/ || $6 == "<reason>" { print "line " NR ": no reason"; bad = 1 }
    END { exit bad }
  ' "$allowed" >&2 || die "bad $allowed"
  local file folder
  while IFS=$'\t' read -r file _; do
    case $file in '' | '#'*) continue ;; esac
    [ -f "$root/$file" ] || die "$allowed names $file: no such file"
    folder=${file%/*}
    # A line for a package that is never mutated would sit there unchecked.
    case " ${packages[*]} $* " in
      *" ${folder#internal/} "*) ;;
      *) die "$allowed names $file: its package is not mutated" ;;
    esac
  done <"$allowed"
}

# gremlins changes a copy. Downloads and Node modules stay behind: every copy of them costs disk.
copy_tree() {
  mkdir "$tmp/tree"
  tar -C "$root" --exclude=./.git --exclude=./.lab --exclude=node_modules -cf - . | tar -C "$tmp/tree" -xf -
}

# run_gremlins NAME: leave the report in $tmp/NAME.json.
run_gremlins() {
  local name=$1 m flags=()
  for m in "${mutators[@]}"; do flags+=("--$m=true"); done
  # One worker, always. gremlins changes one shared syntax tree for each mutant, so two workers see
  # each other's changes: with four it reported mutants as killed that live.
  (cd "$tmp/tree" && TMPDIR=$tmp "$gremlins" unleash --workers 1 \
    --timeout-coefficient "$timeout_coefficient" --output "$tmp/$name.json" "${flags[@]}" \
    "./internal/$name") 2>&1 | tee "$tmp/$name.log" || die "$name: gremlins failed"
  # It only logs a mutant it could not apply or undo, leaves it out, and exits 0.
  ! grep -q 'ERROR' "$tmp/$name.log" || die "$name: gremlins reported an error"
  ! grep -q 'No results to report' "$tmp/$name.log" || die "$name: no mutants"
  [ -s "$tmp/$name.json" ] || die "$name: gremlins wrote no report"
}

# operators KIND: what gremlins puts in place of what, longest first.
operators() {
  case $1 in
    ARITHMETIC_BASE) echo '+:- *:/ /:* %:* -:+' ;;
    CONDITIONALS_BOUNDARY) echo '>=:> <=:< >:>= <:<=' ;;
    CONDITIONALS_NEGATION) echo '==:!= !=:== >=:< <=:> >:<= <:>=' ;;
    INCREMENT_DECREMENT) echo '++:-- --:++' ;;
    INVERT_ASSIGNMENTS) echo '+=:-= -=:+= *=:/= /=:*=' ;;
    INVERT_BITWISE) echo '&^:& <<:>> >>:<< &:| |:& ^:&' ;;
    INVERT_BWASSIGN) echo '&^=:&= <<=:>>= >>=:<<= &=:|= |=:&= ^=:&=' ;;
    INVERT_LOGICAL) echo '&&:|| ||:&&' ;;
    INVERT_LOOPCTRL) echo 'break:continue continue:break' ;;
    INVERT_NEGATIVES) echo '-:+' ;;
    REMOVE_SELF_ASSIGNMENTS) echo '&^=:= <<=:= >>=:= +=:= -=:= *=:= /=:= %=:= &=:= |=:= ^=:=' ;;
  esac
}

# mutate_line FILE LINE COLUMN KIND: change the operator that starts at that byte of the line.
mutate_line() {
  local pair
  for pair in $(set -f && operators "$4"); do
    if OLD=${pair%%:*} NEW=${pair#*:} LC_ALL=C awk -v line="$2" -v col="$3" '
      NR == line && substr($0, col, length(ENVIRON["OLD"])) == ENVIRON["OLD"] {
        $0 = substr($0, 1, col - 1) ENVIRON["NEW"] substr($0, col + length(ENVIRON["OLD"])); done = 1
      }
      { print }
      END { exit !done }
    ' "$1" >"$tmp/mutated"; then
      cp "$tmp/mutated" "$1"
      return
    fi
  done
  die "$1:$2:$3: no operator of kind $4 there"
}

# rerun NAME FILE LINE COLUMN KIND: print what the tests say about one mutant.
rerun() {
  local path=$tmp/tree/internal/$1/$2 result=killed
  cp "$path" "$tmp/original"
  mutate_line "$path" "$3" "$4" "$5"
  if ! (cd "$tmp/tree" && go test -c -o "$tmp/test.bin" "./internal/$1") >"$tmp/rerun.log" 2>&1; then
    result='not viable'
  elif (cd "$tmp/tree" && go test -failfast -timeout "$rerun_timeout" "./internal/$1") >"$tmp/rerun.log" 2>&1; then
    result=lived
  elif grep -q 'panic: test timed out after' "$tmp/rerun.log"; then
    result='timed out'
  fi
  cp "$tmp/original" "$path"
  echo "$result"
}

# survivors NAME: one line for each mutant that was not killed, as the allowed list writes it,
# without the reason. NOT VIABLE did not compile, so no test could run it.
survivors() {
  local name=$1 file type status line column text
  jq -r '
    [.files[] | .file_name as $f | .mutations[] | . + {file: $f}] as $all
    | if ($all | length) == 0 then error("no mutants") else $all[] end
    | if (.status | IN("KILLED", "LIVED", "NOT COVERED", "TIMED OUT", "NOT VIABLE") | not)
      then error("status \(.status)") else . end
    | select(.status != "NOT VIABLE")
    | [.file, .type, (.status | ascii_downcase), .line, .column] | @tsv
  ' "$tmp/$name.json" >"$tmp/$name.all" 2>"$tmp/jq.err" ||
    die "$name: cannot read the report: $(cat "$tmp/jq.err")"
  while IFS=$'\t' read -r file type status line column; do
    # gremlins takes what runs from the coverage profile, and Go's profile has no block for the
    # expression of a "case" or of a package constant. It never tries those, so they are tried here.
    if [ "$status" = 'not covered' ]; then
      status=$(rerun "$name" "$file" "$line" "$column" "$type") || die "$name: could not try $file:$line"
      echo "$status $type at $file:$line:$column (run by this script)" >&2
      [ "$status" != 'not viable' ] || continue
    fi
    text=$(code_at "$tmp/tree/internal/$name/$file" "$line")
    [ -n "$text" ] || die "$name: the report names line $line of $file, which is empty or missing"
    printf 'internal/%s/%s\t%s\t%s\t%s\t%s\t%s\n' "$name" "$file" "$type" "$status" "$column" "$text" "$line"
  done <"$tmp/$name.all" >"$tmp/$name.results"
  grep -v $'\tkilled\t' "$tmp/$name.results" | cut -f1-5 | LC_ALL=C sort || true
}

# code_at FILE LINE: how the allowed list names a line. Its number would change with every line added
# above it, so its text does. A bare "continue" or "break" says nothing, so it takes the line above.
code_at() {
  awk -v want="$2" '
    { sub(/^[ \t]+/, "") }
    NR == want { print ($0 == "continue" || $0 == "break" ? above " " : "") $0; exit }
    { above = $0 }
  ' "$1"
}

# compare NAME: the survivors and the allowed lines of the package must be the same, one for one.
compare() {
  local name=$1 total killed ok=0
  survivors "$name" >"$tmp/$name.found"
  awk -F'\t' -v dir="internal/$name" '
    /^#/ || /^$/ { next }
    { folder = $1; sub(/\/[^\/]*$/, "", folder) }
    folder == dir { print $1 "\t" $2 "\t" $3 "\t" $4 "\t" $5 }
  ' "$allowed" | LC_ALL=C sort >"$tmp/$name.allowed"
  LC_ALL=C comm -23 "$tmp/$name.found" "$tmp/$name.allowed" >"$tmp/$name.new"
  LC_ALL=C comm -13 "$tmp/$name.found" "$tmp/$name.allowed" >"$tmp/$name.stale"
  total=$(wc -l <"$tmp/$name.results")
  killed=$(grep -c $'\tkilled\t' "$tmp/$name.results" || true)

  if [ -s "$tmp/$name.new" ]; then
    say "$name: these mutants were not killed. Write a test that fails for each. Only if nobody can see"
    say "the change, add the line to scripts/mutants-allowed.txt with a reason a reader can check"
    say "(fields: file, mutator, kind, column, text of the line, reason):"
    sed 's/$/\t<reason>/' "$tmp/$name.new" >&2
    say "$name: where each of them is now:"
    awk -F'\t' 'NR == FNR { new[$0] = 1; next }
      ($1 FS $2 FS $3 FS $4 FS $5) in new { print "  " $1 ":" $6 ":" $4 " " $2 " " $3 }
    ' "$tmp/$name.new" "$tmp/$name.results" >&2
    ok=1
  fi
  if [ -s "$tmp/$name.stale" ]; then
    say "$name: these allowed lines are not needed. The mutant is killed now, or the line of code"
    say "changed. Remove them, or copy the new line from the list above and check the reason again:"
    cat "$tmp/$name.stale" >&2
    ok=1
  fi
  # Tests that pass and catch nothing, or a tool that judged nothing.
  [ "$killed" -gt 0 ] || { say "$name: no mutant was killed" && ok=1; }
  local left=allowed
  [ "$ok" -eq 0 ] || left="not killed, see above"
  echo "$name: $((total)) mutants, $((killed)) killed, $(($(wc -l <"$tmp/$name.found"))) $left"
  [ "$ok" -eq 0 ] || failed=1
}

# unchanged NAME WHEN: go test fails the same way for a broken test, a full disk and a killed mutant,
# so the unchanged package has to pass before and after. Not with -cover: gremlins times its own -cover
# run, build and all, and takes the limit for each mutant from that.
unchanged() {
  (cd "$tmp/tree" && go test "./internal/$1") >"$tmp/test.log" 2>&1 ||
    { cat "$tmp/test.log" >&2 && die "$1: tests do not pass $2 any mutant"; }
}

mutate() {
  local name
  failed=0
  command -v jq >/dev/null || die "jq is needed to read the report"
  for name in "$@"; do
    [ -d "$root/internal/$name" ] || die "no such package: internal/$name"
  done
  check_allowed "$@"
  gremlins=${MUTANTS_GREMLINS:-} # set only by scripts/mutants-test.sh
  if [ -z "$gremlins" ]; then
    # go checks what it downloads against the public checksum database.
    go install "github.com/go-gremlins/gremlins/cmd/gremlins@$gremlins_version"
    gremlins=$GOBIN/gremlins
  fi
  copy_tree
  for name in "$@"; do
    unchanged "$name" before
    run_gremlins "$name"
    # compare sets failed. "compare || ..." would switch set -e off inside it.
    compare "$name"
    unchanged "$name" after
  done
  return "$failed"
}

fuzz() {
  local name target targets execs
  cd "$root"
  for name in "${fuzzed[@]}"; do
    targets=$(go test -list '^Fuzz' "./internal/$name" | grep '^Fuzz') || die "$name: no fuzz test"
    for target in $targets; do
      go test -run '^$' -fuzz "^$target\$" -fuzztime "$fuzz_time" -fuzzminimizetime 1x \
        "./internal/$name" | tee "$tmp/fuzz.log" || die "$name: $target failed"
      execs=$(sed -n 's/.*execs: \([0-9]*\).*/\1/p' "$tmp/fuzz.log" | tail -n 1)
      [ "${execs:-0}" -ge "$min_execs" ] ||
        die "$name: $target tried ${execs:-0} inputs, want at least $min_execs"
    done
  done
}

case ${1:-all} in
  all)
    mutate "${packages[@]}"
    fuzz
    ;;
  fuzz) fuzz ;;
  part)
    [ "${2:-0}" -ge 1 ] && [ "$2" -le "${3:-0}" ] || die "usage: mutants.sh part I N"
    chosen=()
    for ((i = $2 - 1; i < ${#packages[@]}; i += $3)); do chosen+=("${packages[i]}"); done
    mutate "${chosen[@]}"
    ;;
  *) mutate "$@" ;;
esac
