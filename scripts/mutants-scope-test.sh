#!/usr/bin/env bash
# Check what scripts/mutants.sh chooses to try: every package of the judge is in one part, and on a
# pull request everything a change can reach is tried. A package that is left out looks exactly like a
# package with no holes. scripts/mutants-test.sh runs this.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
tmp=$(mktemp -d "${TMPDIR:-/tmp}/mutants-scope-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
export GOTOOLCHAIN=local GOWORK=off MUTANTS_GOCACHE=${MUTANTS_GOCACHE:-$tmp/cache} MUTANTS_COEFFICIENT=200

judge=(agree breaks cluster clusterrun clusterverdict fired fits follow kinds noticed questions record rows runfolder runshape situation storejudge table)
others=(fakeetcd minus observe replay shape)
failed=0
fail() { echo "mutants-scope-test.sh: $*" >&2 && failed=1; }

# A module with every package of the two lists, each with a function and a test of it.
dir=$tmp/module
mkdir -p "$dir/scripts" "$dir/docs"
cp "$here/mutants.sh" "$here/mutants-try.sh" "$here/mutants-scope.sh" "$dir/scripts/"
: >"$dir/scripts/mutants-allowed.txt"
: >"$dir/scripts/mutants-by-hand.txt"
printf 'module tmp\n\ngo 1.22\n' >"$dir/go.mod"
# package NAME: write it anew, importing nothing.
package() {
  mkdir -p "$dir/internal/$1"
  printf 'package %s\n\nfunc Positive(n int) bool {\n\treturn n > 0\n}\n' "$1" >"$dir/internal/$1/p.go"
  printf 'package %s\n\nimport "testing"\n\nfunc TestPositive(t *testing.T) {\n\tif Positive(0) || !Positive(1) {\n\t\tt.Error("wrong")\n\t}\n}\n' \
    "$1" >"$dir/internal/$1/p_test.go"
}
for name in "${judge[@]}" "${others[@]}"; do package "$name"; done

# expect pass|fail PATTERN ARG...: run the copy of the script. The pattern makes sure it passed or
# failed for the planted reason and not for another one.
expect() {
  local want=$1 pattern=$2 got=pass
  shift 2
  (cd "$tmp" && "$dir/scripts/mutants.sh" "$@") >"$tmp/out" 2>&1 || got=fail
  if [ "$got" = "$want" ] && grep -qE -- "$pattern" "$tmp/out"; then return; fi
  fail "line ${BASH_LINENO[0]}: wanted $want with /$pattern/, got $got:"
  cat "$tmp/out" >&2
}

# The lists against the folders.
expect pass 'every package under internal/ is mutated or has a reason' check
# A name that no real package will take.
package unlistedplant
expect fail 'unlistedplant: in no part and not in the list of packages that are not mutated' check
expect fail 'unlistedplant: in no part' part 1 12
expect fail 'unlistedplant: in no part' list HEAD HEAD
expect fail 'unlistedplant: in no part' affected HEAD HEAD
expect fail 'unlistedplant: in no part'
rm -r "$dir/internal/unlistedplant"
mv "$dir/internal/shape" "$tmp/shape"
expect fail 'shape: listed, but there is no such package' check
mv "$tmp/shape" "$dir/internal/shape"
# scope SED: plant a mistake in the lists.
scope() { sed "$1" "$here/mutants-scope.sh" >"$dir/scripts/mutants-scope.sh"; }
scope 's/"record storejudge /"record storejudge record /'
expect fail 'record: in the parts twice' check
scope 's/"record storejudge /"storejudge /'
expect fail 'record: in no part' check
# The shares of a package have to make a whole: negation and rest, or negation, swaps and others.
scope 's/"fired:rest"/"runfolder"/'
expect fail 'fired: its shares do not make a whole: negation$' check
scope 's/"agree:others /"runfolder /'
expect fail 'agree: its shares do not make a whole: negation swaps$' check
scope 's/"agree:swaps"/"agree:rest"/'
expect fail 'agree: its shares do not make a whole: negation others rest$' check
scope 's/"fired:rest"/"fired:rest fired:swaps"/'
expect fail 'fired: its shares do not make a whole: negation rest swaps$' check
scope 's/"fired:rest"/"fired:remainder"/'
expect fail 'fired: its shares do not make a whole: negation remainder$' check
scope 's/"fired:rest"/"fired:rest fired"/'
expect fail 'fired: whole and in shares' check
scope 's/"fakeetcd: /"record: /'
expect fail 'record: mutated and in the list of packages that are not' check
scope 's/"fakeetcd: .*"/"fakeetcd"/'
expect fail 'fakeetcd: no reason' check
mkdir "$dir/internal/shape/wire" && echo 'package wire' >"$dir/internal/shape/wire/w.go"
scope 's|"fakeetcd: |"shape/wire: a reason" &|'
expect fail 'shape/wire: deeper than internal/NAME' check
rm -r "$dir/internal/shape/wire"
scope ''

# The parts of the CI job: together they run every package of the judge, and each kind of mutant once.
# A stand-in for gremlins that reports one killed mutant and notes what it was asked.
mkdir -p "$tmp/bin"
cat >"$tmp/bin/gremlins" <<END
#!/bin/sh
echo "\$*" >>"$tmp/flags"
while [ \$# -gt 0 ]; do [ "\$1" = --output ] && out=\$2; shift; done
echo '{"files":[{"file_name":"p.go","mutations":[{"type":"CONDITIONALS_BOUNDARY","status":"KILLED","line":4,"column":11}]}]}' >"\$out"
END
chmod +x "$tmp/bin/gremlins"
export MUTANTS_GREMLINS=$tmp/bin/gremlins
every=$(printf -- '--%s=true\n' arithmetic-base conditionals-boundary conditionals-negation increment-decrement \
  invert-assignments invert-bitwise invert-bwassign invert-logical invert-loopctrl invert-negatives \
  remove-self-assignments)
: >"$tmp/ran" && : >"$tmp/flags"
for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
  expect pass 'mutants, ' part "$i" 12
  sed -n 's/^\([a-z]*\)[:a-z]*: [0-9]* mutants, .*/\1/p' "$tmp/out" >>"$tmp/ran"
done
ran=$(LC_ALL=C sort -u "$tmp/ran" | tr '\n' ' ')
[ "$ran" = "${judge[*]} " ] || fail "the twelve parts ran: $ran"
for name in "${judge[@]}"; do
  got=$(grep "/internal/$name\$" "$tmp/flags" | tr ' ' '\n' | grep '=true$' | LC_ALL=C sort) || got=''
  [ "$got" = "$every" ] || fail "$name: not every kind of mutant once: $got"
done
expect fail 'there are 12 parts' part 1 9
expect fail 'usage' part 13 12
expect fail 'usage' part 0 12
expect fail 'usage' part 1 12 affected HEAD
expect fail 'usage' part 1 12 other HEAD HEAD
unset MUTANTS_GREMLINS

# What a change can reach. fired imports record, questions imports fired, noticed imports record only
# in a test, follow only in a test of another package, and agree through minus, which is not mutated.
imports() { printf 'package %s\n\nimport _ "tmp/internal/%s"\n' "$2" "$3" >"$dir/internal/$1"; }
imports fired/i.go fired record
imports questions/i.go questions fired
imports noticed/i_test.go noticed record
imports follow/i_test.go follow_test record
imports minus/i.go minus record
imports agree/i.go agree minus
g() { git -C "$dir" -c user.name=test -c user.email=test -c commit.gpgsign=false "$@"; }
commit() { g add -A && g commit -qm "$1" && g rev-parse HEAD; }
g init -q
base=$(commit base)
# change PATH...: a commit on top of base that adds a line to each file.
change() {
  g checkout -q --detach "$base"
  local path
  for path in "$@"; do mkdir -p "$(dirname "$dir/$path")" && echo >>"$dir/$path"; done
  head=$(commit change)
}
# tried 'NAME...' WHAT: what is tried for the change from base to head.
tried() {
  local want=$1 got
  got=$(cd "$tmp" && "$dir/scripts/mutants.sh" list "$base" "$head" 2>&1 | LC_ALL=C sort | tr '\n' ' ') || got="failed: $got"
  [ "$got" = "${want:+$want }" ] || fail "${*:2}: want '$want', got '$got'"
}
# reaches 'NAME...' PATH...: what is tried when these files change.
reaches() {
  local want=$1
  shift
  change "$@"
  tried "$want" "$*"
}
all='agree:negation agree:others agree:swaps breaks cluster:negation cluster:rest clusterrun:negation clusterrun:rest clusterverdict fired:negation fired:rest fits follow kinds noticed questions:negation questions:rest record rows runfolder runshape situation storejudge table:negation table:rest'
reaches 'agree:negation agree:others agree:swaps fired:negation fired:rest follow noticed questions:negation questions:rest record' internal/record/p.go
reaches 'breaks' internal/breaks/p_test.go
reaches 'questions:negation questions:rest' internal/questions/testdata/a.json
reaches 'agree:negation agree:others agree:swaps' internal/minus/p.go
reaches '' docs/a.md README.md specs/watch.qnt cmd/a/main.go lab/run.sh contract/requests.txt scripts/scrub.sh
for path in scripts/mutants.sh scripts/mutants-allowed.txt go.mod go.sum Makefile .github/workflows/check.yml \
  internal/README.md somewhere/new.go; do
  case $path in
    # A line more in these would break what reads them.
    scripts/mutants.sh) reaches "$all" scripts/mutants-new.txt ;;
    scripts/mutants-allowed.txt) reaches "$all" scripts/mutants-allowed.txt docs/a.md ;;
    *) reaches "$all" "$path" ;;
  esac
done
g checkout -q --detach "$base"
g commit -q --allow-empty -m empty
expect pass '^storejudge$' list "$base" HEAD

# A moved file counts where it was and where it is. A test that leaves a package weakens it.
g checkout -q --detach "$base"
mkdir -p "$dir/docs" && g mv internal/breaks/p_test.go docs/p_test.go.txt
head=$(commit moved)
tried 'breaks' 'a test moved out of breaks'

# What main got after the branch left it is not part of the change.
change internal/follow/p.go
main=$head
change internal/breaks/p.go
fork=$base base=$main
tried 'breaks' 'main went on'
base=$fork

# A failure of git or of go list is a failure, never "nothing is affected".
expect fail 'cannot compare' list no-such-commit HEAD
expect fail 'cannot compare' part 1 12 affected no-such-commit HEAD
change internal/record/p.go
echo 'not Go' >"$dir/internal/shape/p.go"
expect fail 'go list failed' list "$base" "$head"
expect fail 'go list failed' affected "$base" "$head"
package shape

# Nothing to try is said in words, and only the packages of the part are tried.
change docs/a.md
expect pass 'NOTHING WAS TRIED: no package of part 7 of 12 is reached' part 7 12 affected "$base" "$head"
expect pass 'NOTHING WAS TRIED: no package is reached' affected "$base" "$head"
change internal/breaks/p.go
expect pass 'NOTHING WAS TRIED: no package of part 1 of 12' part 1 12 affected "$base" "$head"
expect pass '^breaks: [0-9]+ mutants' part 7 12 affected "$base" "$head"

# A mutant that survives in a package that only imports the changed one. The real gremlins.
imports agree/i.go agree shape
imports follow/i_test.go follow_test shape
imports noticed/i_test.go noticed shape
rm "$dir/internal/questions/i.go"
base=$(commit narrower)
printf 'package fired\n\nimport "testing"\n\nfunc TestPositive(t *testing.T) { Positive(1) }\n' >"$dir/internal/fired/p_test.go"
base=$(commit weak)
change internal/record/p.go
expect fail 'internal/fired/p.go:[0-9]+:[0-9]+ CONDITIONALS_NEGATION lived' affected "$base" "$head"
grep -qE '^record: [0-9]+ mutants' "$tmp/out" || fail 'the changed package was not tried'

# The real packages: a change in record reaches every mutated package that imports it, tests
# included. go itself says who does, so this does not go stale.
real=$tmp/real
mkdir "$real"
tar -C "$root" -cf - go.mod go.sum internal scripts | tar -C "$real" -xf -
dir=$real
g init -q
base=$(commit base)
change internal/record/record.go
want=''
for name in "${judge[@]}"; do
  deps=$(cd "$real" && go list -deps -test "./internal/$name")
  ! grep -q '/internal/record$' <<<"$deps" || want="$want$name "
done
got=$(cd "$tmp" && "$real/scripts/mutants.sh" list "$base" "$head" | sed 's/:.*//' | LC_ALL=C sort -u | tr '\n' ' ')
for name in $want; do
  [[ " $got" == *" $name "* ]] || fail "a change in record does not reach $name: $got"
done
[[ " $want" == *" agree "* && " $want" == *" questions "* ]] || fail "go found too few importers of record: $want"
expect pass 'every package under internal/' check

[ "$failed" -ne 0 ] || echo 'mutants-scope-test.sh: passed'
exit $failed
