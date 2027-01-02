#!/usr/bin/env bash
# Change the code that decides a verdict one line at a time. A test must fail each time.
# Usage: scripts/mutants.sh [all | part I N [affected BASE HEAD] | affected BASE HEAD | list BASE HEAD |
#                            check | fuzz | NAME...]
# NAME is a folder under internal/, or a share of it: NAME:negation is its negated conditions and
# NAME:rest every other kind of mutant. NAME:swaps and NAME:others are that rest in two.
# "part I N" runs one of the N parts of scripts/mutants-scope.sh, so that CI can share the work.
# "affected" tries only what the change from BASE to HEAD can reach, "list" prints what that is, and
# "check" compares the lists of packages with the folders.
#
# A mutant that no test kills needs a line in scripts/mutants-allowed.txt. gremlins changes only
# operators; where that says next to nothing, scripts/mutants-by-hand.txt has more changes. Anything that keeps the run
# from being trusted fails too: it must never look like "no survivors".
set -euo pipefail

# How many inputs each fuzz test of a package gets. A count and not a time: when a time is up, Go can
# call that a failure ("context deadline exceeded", https://github.com/golang/go/issues/75804). Each is
# more than 30 seconds gave on any machine of GitHub in the four runs that were looked at. The one of
# kinds is less: it took about 20 seconds for each of its three readers in one run there. They are tiny.
fuzzed=("record 2000000x" "breaks 500000x" "kinds 1000000x" "fits 1000000x")

gremlins_version=v0.6.0
# The test run of a mutant may take this many times the test run of the unchanged package.
timeout_coefficient=${MUTANTS_COEFFICIENT:-15} # the variable is for scripts/mutants-test.sh
# The same limit for the mutants this script runs itself. go test counts only the test, not the build.
rerun_timeout=${MUTANTS_TIMEOUT:-60s}
# Without -fuzzminimizetime 1x, Go spends its time shrinking inputs and tries almost nothing. A run
# under this many inputs did not really fuzz.
min_execs=10000
# Every mutator gremlins has. Some are off by default, and a config file could turn others off.
mutators=(arithmetic-base conditionals-boundary conditionals-negation increment-decrement
  invert-assignments invert-bitwise invert-bwassign invert-logical invert-loopctrl invert-negatives
  remove-self-assignments)

root=$(cd "$(dirname "$0")/.." && pwd)
allowed=$root/scripts/mutants-allowed.txt
hand=$root/scripts/mutants-by-hand.txt
# Without the slash that TMPDIR ends in on a Mac: tests compare paths under it, and "//" is not "/".
base=${TMPDIR:-/tmp}
tmp=$(mktemp -d "${base%/}/mutants.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
# Its own build cache: every mutant adds to it, and it goes away with the run. mutants-test.sh shares
# one between its many runs.
export GOCACHE=${MUTANTS_GOCACHE:-$tmp/cache} GOBIN=$tmp/bin
# A cached test result would make gremlins measure a time near zero, and then every mutant times out.
# go test also runs go vet, and its complaint looks like a killed mutant. make check runs vet.
export GOFLAGS="${GOFLAGS:-} -count=1 -vet=off"

# shellcheck source=scripts/mutants-try.sh
source "$root/scripts/mutants-try.sh"
# shellcheck source=scripts/mutants-scope.sh
source "$root/scripts/mutants-scope.sh"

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
  [ -f "$hand" ] || die "missing $hand"
  awk -F'\t' '
    /^#/ || /^$/ { next }
    NF != 3 || $2 == "" || $3 == "" { print "line " NR ": want three fields with tabs between them"; bad = 1 }
    END { exit bad }
  ' "$hand" >&2 || die "bad $hand"
  local file folder known=" ${packages[*]} $* "
  while IFS=$'\t' read -r file _; do
    case $file in '' | '#'*) continue ;; esac
    [ -f "$root/$file" ] || die "a list of mutants names $file: no such file"
    folder=${file%/*}
    # A line for a package that is never mutated would sit there unchecked.
    case ${known//:/ :} in # "agree:rest" also knows agree
      *" ${folder#internal/} "*) ;;
      *) die "a list of mutants names $file: its package is not mutated" ;;
    esac
  # echo: a last line without a newline would be lost, or joined to the next file.
  done < <(cat "$allowed" && echo && cat "$hand" && echo)
}

# gremlins changes a copy. Downloads and Node modules stay behind: every copy of them costs disk.
copy_tree() {
  mkdir "$tmp/tree"
  tar -C "$root" --exclude=./.git --exclude=./.lab --exclude=node_modules -cf - . | tar -C "$tmp/tree" -xf -
}

# takes SHARE MUTATOR: whether that share of a package tries it. No share is the whole package.
takes() {
  case $1 in
    '') true ;;
    negation) [ "$2" = conditionals-negation ] ;;
    rest) [ "$2" != conditionals-negation ] ;;
    swaps) [ "$2" = conditionals-boundary ] || [ "$2" = invert-logical ] ;;
    others) takes rest "$2" && ! takes swaps "$2" ;;
    *) false ;; # no mutator: the run fails with "no mutants"
  esac
}

# run_gremlins NAME SHARE: leave the report in $tmp/NAME.json.
run_gremlins() {
  local name=$1 m on flags=()
  for m in "${mutators[@]}"; do
    on=false
    ! takes "$2" "$m" || on=true
    flags+=("--$m=$on")
  done
  # One worker, always. gremlins reads one shared syntax tree to list the mutants while workers change it.
  # Commit b650552 says more workers reported living mutants as killed. That was not seen again: four
  # gave the same counts as one on record, breaks, storejudge, noticed, fired and questions.
  (cd "$tmp/tree" && TMPDIR=$tmp "$gremlins" unleash --workers 1 \
    --timeout-coefficient "$timeout_coefficient" --output "$tmp/$name.json" "${flags[@]}" \
    "./internal/$name") 2>&1 | tee "$tmp/$name.log" || die "$name: gremlins failed"
  # It only logs a mutant it could not apply or undo, leaves it out, and exits 0.
  ! grep -q 'ERROR' "$tmp/$name.log" || die "$name: gremlins reported an error"
  ! grep -q 'No results to report' "$tmp/$name.log" || die "$name: no mutants"
  [ -s "$tmp/$name.json" ] || die "$name: gremlins wrote no report"
}

# survivors NAME: write a line for each mutant to $NAME.results, and print those that were not killed
# as the allowed list writes them, without the reason. A mutant that does not compile is left out.
survivors() {
  local name=$1 file type status line column text how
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
    # And go test exits 1 for a mutant that does not compile, so gremlins calls it killed. These
    # kinds can fail to compile. The others only swap operators that take the same types.
    case $status:$type in
      'not covered':*) how= ;;
      killed:ARITHMETIC_BASE | killed:INVERT_ASSIGNMENTS | killed:INVERT_BITWISE | killed:INVERT_BWASSIGN) how=built ;;
      killed:INVERT_LOOPCTRL | killed:INVERT_NEGATIVES | killed:REMOVE_SELF_ASSIGNMENTS) how=built ;;
      *) how=none ;;
    esac
    if [ "$how" != none ]; then
      status=$(rerun "$name" "$file" "$line" "$column" "$type" $how) || die "$name: could not try $file:$line"
      [ -n "$how" ] || echo "$status $type at $file:$line:$column (run by this script)" >&2
      if [ "$status" = 'not viable' ]; then
        echo "not viable $type at $file:$line:$column: does not compile, so it is not counted" >&2
        continue
      fi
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

# compare NAME SHARE: the survivors and the allowed lines of the package must be the same, one for one.
compare() {
  local name=$1 share=$2 unit=$1${2:+:$2} m others=' ' total killed ok=0
  survivors "$name" >"$tmp/$name.found"
  # After the line above: it adds to the results, and they are not for the allowed list. One share does it.
  [ "$share" = negation ] || [ "$share" = swaps ] || by_hand "$name"
  ! grep -q $'\tBY_HAND\t[^k]' "$tmp/$name.results" || ok=1 # one that was not killed; it said which
  # The kinds of the other shares are left out, and not "only mine are taken": a wrong name shows up.
  for m in "${mutators[@]}"; do
    takes "$share" "$m" || others="$others$(tr 'a-z-' 'A-Z_' <<<"$m") "
  done
  awk -F'\t' -v dir="internal/$name" -v others="$others" '
    /^#/ || /^$/ { next }
    { folder = $1; sub(/\/[^\/]*$/, "", folder) }
    folder == dir && !index(others, " " $2 " ") { print $1 "\t" $2 "\t" $3 "\t" $4 "\t" $5 }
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
  # When all is well, what was not killed is what is allowed. A change by hand never is.
  local left=allowed
  [ "$ok" -eq 0 ] || left="not killed, see above"
  echo "$unit: $((total)) mutants, $((killed)) killed, $((total - killed)) $left"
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
  local unit name share
  failed=0
  command -v jq >/dev/null || die "jq is needed to read the report"
  for unit in "$@"; do
    [ -d "$root/internal/${unit%:*}" ] || die "no such package: internal/${unit%:*}"
  done
  check_allowed "$@"
  gremlins=${MUTANTS_GREMLINS:-} # set only by scripts/mutants-test.sh
  if [ -z "$gremlins" ]; then
    # go checks what it downloads against the public checksum database.
    go install "github.com/go-gremlins/gremlins/cmd/gremlins@$gremlins_version"
    gremlins=$GOBIN/gremlins
  fi
  copy_tree
  for unit in "$@"; do
    name=${unit%:*}
    share=${unit#"$name"}
    share=${share#:}
    unchanged "$name" before
    run_gremlins "$name" "$share"
    # compare sets failed. "compare || ..." would switch set -e off inside it.
    compare "$name" "$share"
    unchanged "$name" after
  done
  return "$failed"
}

fuzz() {
  local entry name count target targets execs
  cd "$root"
  for entry in "${fuzzed[@]}"; do
    name=${entry% *}
    count=${MUTANTS_FUZZCOUNT:-${entry#* }} # the variable is for scripts/mutants-test.sh
    [[ $count =~ ^[0-9]+x$ ]] || die "$name: fuzz for a count such as 20000x, not for $count"
    targets=$(go test -list '^Fuzz' "./internal/$name" | grep '^Fuzz') || die "$name: no fuzz test"
    for target in $targets; do
      go test -run '^$' -fuzz "^$target\$" -fuzztime "$count" -fuzzminimizetime 1x \
        "./internal/$name" | tee "$tmp/fuzz.log" || die "$name: $target failed"
      execs=$(sed -n 's/.*execs: \([0-9]*\).*/\1/p' "$tmp/fuzz.log" | tail -n 1)
      [ "${execs:-0}" -ge "$min_execs" ] ||
        die "$name: $target tried ${execs:-0} inputs, want at least $min_execs"
    done
  done
}

usage() { die "usage: mutants.sh part I N [affected BASE HEAD], or affected BASE HEAD, or list BASE HEAD"; }

case ${1:-all} in
  all)
    check_scope
    mutate "${packages[@]}"
    fuzz
    ;;
  fuzz)
    [ $# -eq 1 ] || usage
    fuzz
    ;;
  check)
    check_scope
    echo 'mutants.sh: every package under internal/ is mutated or has a reason'
    ;;
  list)
    [ $# -eq 3 ] || usage
    check_scope
    affected_units "$2" "$3" "${packages[@]}"
    ;;
  affected)
    [ $# -eq 3 ] || usage
    check_scope
    affected '' "$2" "$3" "${packages[@]}"
    ;;
  part)
    [ "${3:-0}" -eq ${#parts[@]} ] || die "there are ${#parts[@]} parts, not ${3:-0}"
    [ "${2:-0}" -ge 1 ] && [ "$2" -le "$3" ] || usage
    read -ra chosen <<<"${parts[$2 - 1]}"
    check_scope
    if [ $# -eq 3 ]; then
      mutate "${chosen[@]}"
    else
      [ $# -eq 6 ] && [ "$4" = affected ] || usage
      affected " of part $2 of $3" "$5" "$6" "${chosen[@]}"
    fi
    ;;
  *) mutate "$@" ;;
esac
