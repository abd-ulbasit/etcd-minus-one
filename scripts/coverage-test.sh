#!/usr/bin/env bash
# Check that scripts/coverage.sh fails when it must. It builds small throwaway modules, which need no
# download, and runs the script on each. Without this, a floor that lets everything pass would look green.
set -euo pipefail
script=$(cd "$(dirname "$0")" && pwd)/coverage.sh
tmp=$(mktemp -d "${TMPDIR:-/tmp}/coverage-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
export GOPROXY=off GOTOOLCHAIN=local GOWORK=off

# module NAME: a new empty module; later files go into it.
module() {
  dir=$tmp/$1
  mkdir -p "$dir"
  printf 'module tmp\n\ngo 1.22\n' >"$dir/go.mod"
}

# file PATH: write standard input to PATH inside the module.
file() {
  mkdir -p "$dir/$(dirname "$1")"
  cat >"$dir/$1"
}

# part NAME RUN SKIPPED: package NAME with RUN+3 statements its test runs and SKIPPED it does not.
# The test runs them 100 times, so that how often a statement ran cannot count towards the floor.
part() {
  {
    printf 'package %s\n\nfunc F(more bool) (n int) {\n\tn = 0\n' "$1"
    for ((i = 0; i < $2; i++)); do printf '\tn++\n'; done
    printf '\tif more {\n'
    for ((i = 0; i < $3; i++)); do printf '\t\tn++\n'; done
    printf '\t}\n\treturn n\n}\n'
  } | file "$1/$1.go"
  printf 'package %s\n\nimport "testing"\n\nfunc TestF(t *testing.T) {\n\tfor range 100 {\n\t\tF(false)\n\t}\n}\n' "$1" | file "$1/$1_test.go"
}

# expect pass|fail PATTERN: run the script on the module. The pattern makes sure it failed for the
# reason we planted and not for another one, such as a module that does not build. A module with its own
# copy of the script is run as "make test" runs it: with no folder, and here from somewhere else.
failed=0
expect() {
  local got=pass run=("$script" "$dir")
  [ ! -e "$dir/scripts/coverage.sh" ] || run=("$dir/scripts/coverage.sh")
  (cd "$tmp" && "${run[@]}") >"$dir.out" 2>&1 || got=fail
  if [ "$got" = "$1" ] && grep -qE -- "$2" "$dir.out"; then return; fi
  echo "coverage-test.sh: ${dir##*/}: wanted $1 with /$2/, got $got:" >&2
  cat "$dir.out" >&2
  failed=1
}

module below && part p 18 4 # 21 of 25
expect fail '84\.0% +tmp/p +below'

module enough && part p 14 3 # 17 of 20
expect pass '85\.0% +tmp/p$'

# 96 of 113 is 84.96%, which go prints as 85.0%. It is still under the floor.
module nearly && part p 93 17
expect fail '85\.0% +tmp/p +below'

module untested && file p/p.go <<'GO'
package p

func F() int { return 1 }
GO
expect fail '0\.0% +tmp/p +no tests'

module onlytypes && file p/p.go <<'GO'
package p

type T struct{}
GO
expect fail 'tmp/p +no tests'

# With a test file there is nothing left to ask of it, but the file has to hold a test.
echo 'package p' | file p/p_test.go
expect fail 'tmp/p +no tests'
printf 'package p\n\nimport "testing"\n\nfunc TestT(t *testing.T) { _ = T{} }\n' | file p/p_test.go
expect pass '- +tmp/p$'

# Setting up the package counts as covered, so 100% can be reached with no test at all.
module initonly && file p/p.go <<'GO'
package p

var n int

func init() { n++ }
GO
echo 'package p' | file p/p_test.go
expect fail '100\.0% +tmp/p +no tests'

module failing && part p 1 0 && file p/bad_test.go <<'GO'
package p

import "testing"

// Fails only when run in full, so that -short cannot slip into the script.
func TestBad(t *testing.T) {
	if !testing.Short() {
		t.Error("planted failure")
	}
}
GO
expect fail 'planted failure'

module race && file p/p.go <<'GO'
package p

func F() (n int) {
	done := make(chan bool)
	go func() {
		n = 1
		done <- true
	}()
	n = 2
	<-done
	return n
}
GO
file p/p_test.go <<'GO'
package p

import "testing"

func TestF(t *testing.T) { F() }
GO
expect fail 'WARNING: DATA RACE'

module command && file main.go <<'GO'
package main

func main() { println() }
GO
expect pass '0\.0% +tmp +main'

# Only the exact package name exempts: not the folder, as all our commands live under cmd/, and not a
# name with "main" in it.
module folder && file cmd/main/x.go <<'GO'
package domain

func F() {}
GO
expect fail 'tmp/cmd/main +no tests'

# main has no floor, but its tests still count.
file main_test.go <<'GO'
package main

import "testing"

func TestBad(t *testing.T) { t.Error("planted failure in main") }
GO
expect fail 'planted failure in main'

# Go ends no line for a package with no statements and no tests: the next one is glued to it.
module glued && part z 1 0 && file a/a.go <<'GO'
package main

func main() {}
GO
file b/b.go <<'GO'
package b

func F() {}
GO
expect fail 'tmp/b +no tests'
rm -r "$dir/b"
expect pass 'tmp/a +main'

module order && part high 14 0 && part low 14 3
expect pass 'tmp/low'
[ "$(grep -oE 'tmp/[a-z]+' "$dir.out" | tr '\n' ' ')" = "tmp/low tmp/high " ] ||
  { echo "coverage-test.sh: order: lowest is not first" >&2 && cat "$dir.out" >&2 && failed=1; }

# With no folder given, the script takes the whole repository it is in, not only cmd/.
module default && file cmd/c/main.go <<'GO'
package main

func main() {}
GO
file internal/x/x.go <<'GO'
package x

func F() {}
GO
file scripts/coverage.sh <"$script"
chmod +x "$dir/scripts/coverage.sh"
expect fail 'tmp/internal/x +no tests'

# go test vets before it runs, and that failure counts like any other.
module vet && part p 1 0 && file p/bad.go <<'GO'
package p

import "fmt"

func G() { fmt.Printf("%d", "planted") }
GO
expect fail 'wrong type'

# -v adds lines the script has never seen. It must not skip over them.
module strange && part p 1 0
GOFLAGS="${GOFLAGS:-} -v" expect fail 'do not understand'

# Stand-ins for go, for what the real one cannot be made to do: leave a package out, name it twice,
# name one that is not there, give a number with no profile behind it, or fail after good lines only.
module faked && part p 1 0
mkdir "$tmp/bin"
real=$(command -v go)

# fake BODY: from now on "go test" runs BODY instead.
fake() {
  # shellcheck disable=SC2016  # the new script expands these, not this one
  printf '#!/bin/sh\n[ "$1" = test ] || exec "%s" "$@"\n%s\n' "$real" "$1" >"$tmp/bin/go"
  chmod +x "$tmp/bin/go"
}

fake 'exit 0'
PATH=$tmp/bin:$PATH expect fail 'no result for tmp/p'
fake "\"$real\" \"\$@\" | sed p"
PATH=$tmp/bin:$PATH expect fail 'two results for tmp/p'
fake "\"$real\" \"\$@\" && printf 'ok  \\ttmp/other\\t1s\\tcoverage: 90.0%% of statements\\n'"
PATH=$tmp/bin:$PATH expect fail 'did not name: tmp/other'
fake "printf 'ok  \\ttmp/p\\t1s\\tcoverage: 90.0%% of statements\\n'"
PATH=$tmp/bin:$PATH expect fail 'no profile for tmp/p'
fake "\"$real\" \"\$@\"; exit 1"
PATH=$tmp/bin:$PATH expect fail 'go test failed'

module empty
expect fail 'go test failed'

exit $failed
