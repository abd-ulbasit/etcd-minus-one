#!/usr/bin/env bash
# Judge the committed runs of row 1 again, and compare what the judge says with the committed texts.
# A change to the judge that would change a published answer fails here. If this were wrong, such a
# change would be merged and docs/evidence would tell something the code no longer says.
# "verdict agree" refuses anything but nine runs, so that rule is not repeated here.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C # the order of the folders is the order in the texts
row=docs/evidence/row1
fail() { echo "evidence.sh: $*" >&2 && exit 1; }

for text in table.txt verdicts.txt; do
  [ -s "$row/$text" ] || fail "$row/$text is missing or empty: there is nothing to compare with"
done
# A folder that the pattern of the runs does not find would never be judged, and nobody would know.
# Names that start with a dot count too. No entry and no run at all are then no argument, not a pattern.
shopt -s dotglob nullglob
for entry in "$row"/*; do
  case ${entry##*/} in
    table.txt | verdicts.txt) ;;
    .DS_Store) ;; # macOS leaves it in a folder that Finder has shown
    *-*) [ -f "$entry/want.json" ] || fail "$entry holds no run: it has no want.json" ;;
    *) fail "$entry is neither a run folder (VARIANT-ID) nor one of the two texts" ;;
  esac
done
runs=("$row"/*-*)

# The alert rules are pinned in lab/fetch.sh. An older download may lie beside them.
chart=$(sed -n 's/^ *chart=//p' lab/fetch.sh)
[ -n "$chart" ] || fail 'lab/fetch.sh names no chart'
lab/fetch.sh rules

tmp=$(mktemp -d "${TMPDIR:-/tmp}/evidence.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
# -trimpath lets every clone use the same build cache.
go build -trimpath -o "$tmp/verdict" ./cmd/verdict || fail 'cmd/verdict does not build'

# same NAME: the judge wrote $tmp/NAME. It must be the committed text.
same() {
  diff -u "$row/$1" "$tmp/$1" >&2 || fail "$1: the judge no longer says what is committed (- committed, + now)"
}

# All together first. It takes a moment to refuse a wrong number of folders.
# Standard error is mostly etcd's validator printing every watch event, so it is shown after a crash only.
status=0
# bash 3.2 calls an empty array unset, hence the long form.
"$tmp/verdict" agree -rules ".lab/$chart" ${runs[@]+"${runs[@]}"} >"$tmp/table.txt" 2>"$tmp/err" || status=$?
[ "$status" -le 1 ] || tail -n 20 "$tmp/err" >&2
same table.txt
[ "$status" -eq 0 ] || fail "verdict agree failed with exit code $status"

# Then each run on its own, at most four at once.
mkdir "$tmp/out"
# shellcheck disable=SC2016 # the new shell expands these
printf '%s\0' "${runs[@]}" | xargs -0 -n 1 -P 4 sh -c '
  "$0/verdict" run "$1" >"$0/out/${1##*/}" 2>"$0/out/${1##*/}.err" || {
    status=$?
    [ "$status" -le 1 ] || tail -n 20 "$0/out/${1##*/}.err" >&2
    exit 1
  }' "$tmp" || status=1
for run in "${runs[@]}"; do
  echo "== ${run##*/}"
  cat "$tmp/out/${run##*/}"
done >"$tmp/verdicts.txt"
same verdicts.txt
[ "$status" -eq 0 ] || fail 'verdict run failed for at least one run'
echo "the ${#runs[@]} committed runs of row 1 are judged as before"
