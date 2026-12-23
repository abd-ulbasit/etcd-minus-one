#!/usr/bin/env bash
# Check that scripts/mutants.sh fails when it must. It runs the script on small throwaway modules, and
# on stand-ins for gremlins for what the real one cannot be made to do. A mutation run that lets
# everything pass looks exactly like a judge with no holes, so this runs before the real one.
# shellcheck disable=SC2016  # the stand-ins, not this script, expand what is in single quotes
set -euo pipefail
script=$(cd "$(dirname "$0")" && pwd)/mutants.sh
tmp=$(mktemp -d "${TMPDIR:-/tmp}/mutants-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
export GOTOOLCHAIN=local GOWORK=off MUTANTS_GOCACHE=$tmp/cache
# gremlins gives a mutant a multiple of the time of one unchanged run, by the clock. A busy machine can
# pass 15 times that, and then a mutant here counts as timed out and a case fails for no reason.
export MUTANTS_COEFFICIENT=200

dir=$tmp/module
mkdir -p "$dir/scripts" "$dir/internal/p" "$tmp/bin"
cp "$script" "${script%.sh}-try.sh" "$dir/scripts/"
printf 'module tmp\n\ngo 1.22\n' >"$dir/go.mod"

# The mutant "a >= b" changes nothing anybody can see: it is the known equivalent one.
source_file() {
  printf 'package p\n\nfunc Max(a, b int) int {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n' >"$dir/internal/p/p.go"
}
# tests CASE...: a test with one line per case "a, b, want".
tests() {
  {
    printf 'package p\n\nimport "testing"\n\nfunc TestMax(t *testing.T) {\n'
    for c in "$@"; do
      IFS=' ' read -r a b want <<<"$c"
      printf '\tif Max(%s, %s) != %s {\n\t\tt.Error("wrong")\n\t}\n' "$a" "$b" "$want"
    done
    printf '}\n'
  } >"$dir/internal/p/p_test.go"
}
# hand LINE...: the list of changes written by hand.
hand() {
  : >"$dir/scripts/mutants-by-hand.txt"
  [ $# -eq 0 ] || printf '%s\n' "$@" >"$dir/scripts/mutants-by-hand.txt"
}
hand
# change OLD NEW: one such line for p.go.
change() { printf 'internal/p/p.go\t%s\t%s' "$1" "$2"; }
# allow LINE...: the list of allowed survivors.
allow() {
  : >"$dir/scripts/mutants-allowed.txt"
  [ $# -eq 0 ] || printf '%s\n' "$@" >"$dir/scripts/mutants-allowed.txt"
}
row() { printf 'internal/p/p.go\tCONDITIONALS_BOUNDARY\t%s\t7\t%s\t%s' "$1" "$2" "$3"; }
equivalent=$(row lived 'if a > b {' 'when a equals b both returns give the same number')

# expect pass|fail PATTERN [ARG...]: run the copy of the script on the module. The pattern makes sure it
# failed for the planted reason and not for another one.
failed=0
expect() {
  local want=$1 pattern=$2 got=pass
  shift 2
  [ $# -gt 0 ] || set -- p
  (cd "$tmp" && "$dir/scripts/mutants.sh" "$@") >"$tmp/out" 2>&1 || got=fail
  if [ "$got" = "$want" ] && grep -qE -- "$pattern" "$tmp/out"; then return; fi
  echo "mutants-test.sh: line ${BASH_LINENO[0]}: wanted $want with /$pattern/, got $got:" >&2
  cat "$tmp/out" >&2
  failed=1
}

# The real tool. The equivalent mutant must be reported as lived, and the killed one must not show up.
source_file && tests '1 2 2' '2 1 2' && allow
expect fail 'CONDITIONALS_BOUNDARY.*lived'
if grep -q $'CONDITIONALS_NEGATION\t' "$tmp/out"; then echo "mutants-test.sh: a killed mutant was listed" >&2 && failed=1; fi

allow "$equivalent"
expect pass 'p: 2 mutants, 1 killed, 1 allowed'

# Lines added above do not make the allowed line useless.
sed -i.bak 's/^func Max/\/\/ Max is the larger one.\nfunc Max/' "$dir/internal/p/p.go"
expect pass 'p: 2 mutants, 1 killed, 1 allowed'

# A changed line does, and a line nobody needs fails too.
allow "$equivalent" "$(row lived 'if a >= b {' 'left over')"
expect fail 'not needed'
allow "$(row lived 'if a > b {' '<reason>')"
expect fail 'no reason'
allow 'internal/p/p.go CONDITIONALS_BOUNDARY lived'
expect fail 'six fields'
allow "$(printf 'internal/gone/g.go\tCONDITIONALS_BOUNDARY\tlived\t7\tif a > b {\tgone')"
expect fail 'no such file'
allow

mkdir -p "$dir/internal/r" && echo 'package r' >"$dir/internal/r/r.go"
allow "$(printf 'internal/r/r.go\tCONDITIONALS_BOUNDARY\tlived\t7\tif a > b {\tother')"
expect fail 'its package is not mutated'
allow

# A test that is taken away leaves a survivor.
allow "$equivalent" && tests '1 1 1'
expect fail 'CONDITIONALS_NEGATION.*lived'
tests

# A bare continue is named with the line above it, or it could be any other one.
printf 'package p\n\nfunc Max(a, b int) int {\n\tfor range 1 {\n\t\tif a < b {\n\t\t\tcontinue\n\t\t}\n\t\treturn a\n\t}\n\treturn b\n}\n' \
  >"$dir/internal/p/p.go"
tests '1 2 2' '2 1 2' && allow
expect fail $'INVERT_LOOPCTRL\tlived\t4\tif a < b \{ continue'
expect fail 'internal/p/p.go:6:4 INVERT_LOOPCTRL lived'
source_file && tests '1 2 2' '2 1 2'

# Nothing that was not run may look like nothing that survived.
echo 'package p' >"$dir/internal/p/p_test.go"
expect fail 'no mutant was killed'
printf 'package p\n\nimport "testing"\n\nfunc TestMax(t *testing.T) { Gone() }\n' >"$dir/internal/p/p_test.go"
expect fail 'tests do not pass before any mutant'
tests '1 2 2' '2 1 2'
expect fail 'no such package' absent
mkdir -p "$dir/internal/q" && printf 'package q\n\n// T is a type.\ntype T struct{}\n' >"$dir/internal/q/q.go"
printf 'package q\n\nimport "testing"\n\nfunc TestT(t *testing.T) { _ = T{} }\n' >"$dir/internal/q/q_test.go"
expect fail 'no mutants' q

# gremlins reports what is in a "case" as not covered and does not run it. The script has to.
printf 'package p\n\nfunc Max(a, b int) int {\n\tswitch {\n\tcase a > b:\n\t\treturn a\n\t}\n\treturn b\n}\n' \
  >"$dir/internal/p/p.go"
tests '1 2 2' '2 1 2' && allow
expect fail $'CONDITIONALS_BOUNDARY\tlived\t9\tcase a > b:'
if grep -q $'CONDITIONALS_NEGATION\t' "$tmp/out"; then echo "mutants-test.sh: case: a killed mutant was listed" >&2 && failed=1; fi
tests '1 1 1'
expect fail $'CONDITIONALS_NEGATION\tlived'

# A mutant that never ends is neither killed nor lived.
printf 'package p\n\nfunc Count(n int) int {\n\tfor i := 0; ; i++ {\n\t\tswitch {\n\t\tcase i >= n:\n\t\t\treturn i\n\t\t}\n\t}\n}\n' \
  >"$dir/internal/p/p.go"
printf 'package p\n\nimport "testing"\n\nfunc TestCount(t *testing.T) {\n\tif Count(0) != 0 || Count(2) != 2 {\n\t\tt.Error("wrong")\n\t}\n}\n' \
  >"$dir/internal/p/p_test.go"
MUTANTS_COEFFICIENT=15 MUTANTS_TIMEOUT=2s expect fail $'CONDITIONALS_NEGATION\ttimed out'
source_file && tests '1 2 2' '2 1 2'

# A mutant that does not compile was not killed by any test. gremlins says it was: here it turns &T{} into |T{}.
printf 'package p\n\ntype T struct{ n int }\n\nfunc New() *T {\n\treturn &T{}\n}\n' >"$dir/internal/p/p.go"
printf 'package p\n\nimport "testing"\n\nfunc TestNew(t *testing.T) { New() }\n' >"$dir/internal/p/p_test.go"
allow
expect fail 'no mutant was killed'
grep -q 'not viable INVERT_BITWISE' "$tmp/out" || { echo "mutants-test.sh: the mutant that does not compile was not named" >&2 && failed=1; }

# A complaint of go vet is not a failing test. It has one about "a != 1 || a != 2".
printf 'package p\n\nfunc Other(a int) bool {\n\treturn a != 1 && a != 2\n}\n' >"$dir/internal/p/p.go"
printf 'package p\n\nimport "testing"\n\nfunc TestOther(t *testing.T) { Other(1) }\n' >"$dir/internal/p/p_test.go"
expect fail $'INVERT_LOGICAL\tlived'

# Changes written by hand: each has to compile, be found once and make a test fail.
source_file && tests '1 2 2' '2 1 2' && allow "$equivalent"
hand "$(change 'return b' 'return a')"
expect pass 'p: 3 mutants, 2 killed, 1 allowed'
hand "$(change 'if a > b {' 'if a >= b {')"
expect fail 'by hand.*lived'
hand "$(change 'return b' 'return gone')"
expect fail 'by hand.*not viable'
# A build that fails for another reason than the code is not a mutant that does not compile.
hand "$(change 'package p' 'package other')"
expect fail 'cannot build'
hand "$(change 'return c' 'return a')"
expect fail 'want exactly one line'
hand 'internal/p/p.go return b'
expect fail 'three fields'
hand "$(printf 'internal/r/r.go\tpackage r\tpackage s')"
expect fail 'its package is not mutated'
rm "$dir/scripts/mutants-by-hand.txt"
expect fail 'missing'
hand && allow

# Stand-ins for gremlins. fake BODY: BODY runs with $out set to the report it was asked for.
fake() {
  printf '#!/bin/sh\nwhile [ $# -gt 0 ]; do [ "$1" = --output ] && out=$2; shift; done\n%s\n' "$1" >"$tmp/bin/gremlins"
  chmod +x "$tmp/bin/gremlins"
}
export MUTANTS_GREMLINS=$tmp/bin/gremlins
# report STATUS...: a stand-in that writes a report with one mutant for each status.
report() {
  local list='' s
  for s in "$@"; do list="$list{\"type\":\"CONDITIONALS_BOUNDARY\",\"status\":\"$s\",\"line\":5,\"column\":7},"; done
  fake "echo '{\"files\":[{\"file_name\":\"p.go\",\"mutations\":[${list%,}]}]}' >\"\$out\""
}

fake 'exit 3'
expect fail 'gremlins failed'
fake 'exit 0'
expect fail 'wrote no report'
fake 'echo "{" >"$out"'
expect fail 'cannot read the report'
fake 'echo "{}" >"$out"'
expect fail 'cannot read the report'
fake 'echo "{\"files\":[]}" >"$out"'
expect fail 'no mutants'
report KILLED SKIPPED
expect fail 'cannot read the report'
report KILLED
fake "$(tail -n +3 "$tmp/bin/gremlins"); echo 'ERROR: failed to apply mutation'"
expect fail 'gremlins reported an error'
report LIVED
expect fail 'no mutant was killed'
allow && report KILLED 'TIMED OUT'
expect fail 'CONDITIONALS_BOUNDARY.*timed out'

# The package has to pass after the mutants too: here gremlins leaves the tree broken.
report KILLED
fake "$(tail -n +3 "$tmp/bin/gremlins"); echo broken >>internal/p/p.go"
expect fail 'tests do not pass after any mutant'

# The parts of the CI job: together they run every package of the judge, each one once.
judge=(agree breaks fired follow noticed questions record storejudge)
for name in "${judge[@]}"; do
  mkdir -p "$dir/internal/$name"
  sed "s/^package p/package $name/" "$dir/internal/p/p.go" >"$dir/internal/$name/p.go"
done
report KILLED
for parts in 2 3; do
  : >"$tmp/ran"
  for ((i = 1; i <= parts; i++)); do
    expect pass 'mutants, ' part "$i" "$parts"
    sed -n 's/^\([a-z]*\): [0-9]* mutants, .*/\1/p' "$tmp/out" >>"$tmp/ran"
  done
  ran=$(LC_ALL=C sort "$tmp/ran" | tr '\n' ' ')
  [ "$ran" = "${judge[*]} " ] || { echo "mutants-test.sh: $parts parts ran: $ran" >&2 && failed=1; }
done
expect fail 'usage' part 3 2
expect fail 'usage' part 0 2
unset MUTANTS_GREMLINS

# Fuzzing. A count instead of a time, so that no case depends on how busy the machine is.
# fuzz_test NAME BODY: the fuzz test of a package.
fuzz_test() {
  printf 'package %s\n\nimport "testing"\n\nfunc FuzzIt(f *testing.F) {\n\tf.Add([]byte("a"))\n\tf.Fuzz(func(t *testing.T, b []byte) { %s })\n}\n' \
    "$1" "$2" >"$dir/internal/$1/fuzz_test.go"
}
export MUTANTS_FUZZTIME=20000x
expect fail 'record: no fuzz test' fuzz
fuzz_test record '' && fuzz_test breaks ''
expect pass 'ok[[:space:]]+tmp/internal/breaks' fuzz
MUTANTS_FUZZTIME=100x expect fail 'FuzzIt tried [0-9]+ inputs, want at least' fuzz
fuzz_test breaks 't.Error("planted")'
expect fail 'breaks: FuzzIt failed' fuzz

[ "$failed" -ne 0 ] || echo 'mutants-test.sh: passed'

exit $failed
