#!/usr/bin/env bash
# Run the tests once, with the race detector, and fail when a package other than main has less than 85% of
# its statements covered by its own tests, or has no tests. Usage: scripts/coverage.sh [DIR]
# The floor shows what ran, not what was checked.
set -euo pipefail
cd "${1:-$(dirname "$0")/..}"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/coverage.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

go list -f '{{.ImportPath}} {{.Name}}' ./... >"$tmp/packages"
# Only standard output is read. Warnings from the compiler and linker go past on standard error.
if ! go test -race -cover ./... >"$tmp/results"; then
  cat "$tmp/results" >&2
  echo "coverage.sh: go test failed in $PWD" >&2
  exit 1
fi

# Writes one row per package: the number to sort by, a tab, the line to print.
# Exit 1: a package is under the floor. Exit 2: the output is not what we expect.
status=0
awk -F'\t' -v floor=85 '
  function stop(why) { print "coverage.sh: " why >"/dev/stderr"; broken = 1; exit 2 }
  function row(pkg, number, note,    shown) {
    if (!(pkg in name)) stop("result for a package go list did not name: " pkg)
    if (seen[pkg]++) stop("two results for " pkg)
    if (name[pkg] == "main") note = "main, no floor"
    else if (note != "" || (number != "" && number + 0 < floor)) {
      low = 1
      note = note != "" ? note : "below " floor "%"
    }
    shown = number == "" ? "-" : number "%"
    printf "%s\t%7s  %s%s\n", (number == "" ? 101 : number), shown, pkg, (note == "" ? "" : "  " note)
  }
  FILENAME == ARGV[1] { split($0, f, " "); name[f[1]] = f[2]; next }
  {
    # A package with no statements and no tests gets "<tab>pkg<tab><tab>" and no newline from go.
    while (match($0, /^\t[^\t]+\t\t/) && substr($0, RLENGTH + 1) !~ /^coverage: /) {
      split($0, f, "\t")
      row(f[2], "", "no tests")
      $0 = substr($0, RLENGTH + 1)
    }
    if ($0 == "") next
  }
  NF == 3 && $1 == "?   " && $3 == "[no test files]" { row($2, "", "no tests"); next }
  NF == 4 && ($1 == "ok  " || ($1 == "" && $3 == "")) {
    percent = $4
    if (percent ~ /^coverage: \[no statements\]( \[no tests to run\])?$/) {
      row($2, "", ($4 ~ /no tests to run/ ? "no tests" : "")); next
    }
    if (sub(/^coverage: /, "", percent) && sub(/% of statements( \[no tests to run\])?$/, "", percent) &&
        percent ~ /^[0-9]+\.[0-9]$/) {
      row($2, percent, ($1 == "" ? "no tests" : "")); next
    }
  }
  { stop("do not understand this line from go test: " $0) }
  END {
    if (broken) exit 2
    for (pkg in name) if (!seen[pkg]) stop("no result for " pkg)
    exit low
  }
' "$tmp/packages" "$tmp/results" >"$tmp/rows" || status=$?

sort -n "$tmp/rows" | cut -f2-
[ "$status" -ne 1 ] || echo "coverage.sh: the floor is 85% of statements, by the package's own tests" >&2
exit "$status"
