#!/usr/bin/env bash
# Check that lab/evidence.sh passes on a release as it must be and fails on every other one, each time
# for its own reason. Usage: lab/test-evidence.sh
# The release is made up: 81 runs written by the test code of internal/agree, packed, and served from
# localhost on a port of the system's choice. Each case runs a copy of the script in a small tree.
#
# It exists because a check of the evidence that compares nothing would be green for ever.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C
export COPYFILE_DISABLE=1 # macOS tar would pack files of its own beside ours

lab/fetch.sh rules
chart=$(sed -n 's/^ *chart=//p' lab/fetch.sh)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/test-evidence.XXXXXX")
server=''
trap '[ -z "$server" ] || kill "$server" 2>/dev/null || true; rm -rf "$tmp"' EXIT
fail() { echo "lab/test-evidence.sh: $*" >&2; exit 1; }
sum() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }

# The good release, and the list and the table that belong to it.
MADE_RUNS=$tmp/runs go test -trimpath -tags madeevidence -run '^TestWriteMadeRuns$' -count=1 ./internal/agree
go build -trimpath -o "$tmp/verdict" ./cmd/verdict
mkdir "$tmp/good" "$tmp/served"
for run in "$tmp"/runs/*; do
  tar -czf "$tmp/good/${run##*/}.tar.gz" -C "$tmp/runs" "${run##*/}"
done
(cd "$tmp/good" && sum -- *.tar.gz | sed 's/ \*/  /') >"$tmp/rows.sha256"
# The made runs raise a metric that no alert of the chart reads. One rule of our own names it, so that
# the table shows whether the command looked the alerts up: the comparisons below could not, because
# both of their sides come from the same command.
cp -R ".lab/$chart" "$tmp/$chart"
printf '    - alert: MadeUp\n      expr: increase(mismatch_total[5m]) > 0\n' >"$tmp/$chart/made-up.yaml"
"$tmp/verdict" table -rules "$tmp/$chart" -o "$tmp/TABLE.md" "$tmp"/runs/*
grep -qF 'alerts: MadeUp |' "$tmp/TABLE.md" || fail 'the table names no alert of the metric that was noticed'
# The stop rule over the same runs says one line, on standard output.
said=$("$tmp/verdict" stop-rule "$tmp"/runs/* 2>"$tmp/stop.err") || fail "stop-rule failed: $(cat "$tmp/stop.err")"
[ "$said" = 'fewer than 4 rows can count' ] || fail "stop-rule said: $said"

# Python's server, because it is on the Mac and on GitHub's machines and needs nothing built.
python3 -u -I -m http.server 0 --bind 127.0.0.1 --directory "$tmp/served" >"$tmp/server.log" 2>&1 &
server=$!
disown "$server" # or bash reports the kill at the end
port=''
for _ in $(seq 300); do
  port=$(sed -n 's/^Serving HTTP on .* port \([0-9]*\) .*/\1/p' "$tmp/server.log")
  [ -z "$port" ] || break
  kill -0 "$server" 2>/dev/null || break
  sleep 0.1
done
[ -n "$port" ] || { cat "$tmp/server.log" >&2; fail "the server on localhost did not start"; }

# A stand-in for go hands out the one build, so that no case builds again. The first case does not use it.
mkdir "$tmp/bin"
# shellcheck disable=SC2016 # the new script expands $4, not this one
printf '#!/bin/sh\ncp "%s" "$4"\n' "$tmp/verdict" >"$tmp/bin/go"
chmod +x "$tmp/bin/go"

# tree NAME: a new tree in $dir with all that evidence.sh reads, and its release in $release.
tree() {
  name=$1 dir=$tmp/tree-$1 release=$tmp/served/$1
  mkdir -p "$dir/lab" "$dir/docs/evidence" "$dir/.lab"
  cp lab/env.sh lab/fetch.sh lab/evidence.sh "$dir/lab/"
  cp -R "$tmp/$chart" "$dir/.lab/"
  cp -R "$tmp/good" "$release"
  cp "$tmp/rows.sha256" "$dir/docs/evidence/"
  cp "$tmp/TABLE.md" "$dir/docs/"
}

# expect pass|fail PATTERN...: run the script of $dir. The patterns make sure that it failed for the
# reason we planted and not for another one. A miss leaves a mark and the test goes on.
expect() {
  local want=$1 got=pass pattern ok=1
  shift
  EVIDENCE_URL=http://127.0.0.1:$port/$name "$dir/lab/evidence.sh" >"$dir.out" 2>&1 || got=fail
  [ "$got" = "$want" ] || ok=''
  for pattern in "$@"; do grep -qE -- "$pattern" "$dir.out" || ok=''; done
  [ -n "$ok" ] && return
  touch "$tmp/failed"
  echo "lab/test-evidence.sh: line ${BASH_LINENO[0]}: wanted $want with /$*/, got $got:" >&2
  tail -n 20 "$dir.out" >&2
}

# listed FILE: put the sum of this file of the release into the list, in place of the old one.
listed() {
  grep -v "  $1\$" "$dir/docs/evidence/rows.sha256" >"$dir/list" || true
  (cd "$release" && sum "$1" | sed 's/ \*/  /') >>"$dir/list"
  cp "$dir/list" "$dir/docs/evidence/rows.sha256"
}
# unlisted PATTERN: take the matching lines off the list.
unlisted() {
  grep -v -- "$1" "$dir/docs/evidence/rows.sha256" >"$dir/list" || true
  cp "$dir/list" "$dir/docs/evidence/rows.sha256"
}

# The release as it must be, with the real build.
tree good
cp -R go.mod go.sum cmd internal "$dir/"
all_same=()
for n in 1 2 3 4 5 6 7 8 9; do all_same+=("^row $n: judged again, same\$"); done
expect pass "${all_same[@]}"
export PATH=$tmp/bin:$PATH
# What is in .lab/ is not fetched again, and what Finder leaves there is no mistake.
rm "${release:?}"/*
: >"$dir/.lab/evidence-release/.DS_Store"
expect pass "${all_same[@]}"
# It is checked again all the same.
echo >>"$dir/.lab/evidence-release/clean-row2-6.tar.gz"
expect fail 'evidence-release/clean-row2-6.tar.gz differs from the list'
cp "$tmp/good/clean-row2-6.tar.gz" "$dir/.lab/evidence-release/"
# A line gone from the list, when its file was fetched before.
unlisted ' clean-row2-6.tar.gz$'
expect fail 'clean-row2-6.tar.gz is there and not on the list'

tree list
rm "$dir/docs/evidence/rows.sha256"
expect fail 'rows.sha256 is missing'
: >"$dir/docs/evidence/rows.sha256"
expect fail 'rows.sha256 is empty'
echo >"$dir/docs/evidence/rows.sha256"
expect fail 'line 1 of .*rows.sha256 is not'
sed 's/  /  ..\//' "$tmp/rows.sha256" >"$dir/docs/evidence/rows.sha256"
expect fail 'line 1 of .*rows.sha256 is not'
{ cat "$tmp/rows.sha256" && head -n 1 "$tmp/rows.sha256"; } >"$dir/docs/evidence/rows.sha256"
expect fail 'names break-row1-0.tar.gz twice'

tree byte
# One byte in the middle of one file.
printf 'x' | dd of="$release/twin-row4-3.tar.gz" bs=1 seek=100 conv=notrunc 2>/dev/null
! cmp -s "$release/twin-row4-3.tar.gz" "$tmp/good/twin-row4-3.tar.gz" ||
  printf 'y' | dd of="$release/twin-row4-3.tar.gz" bs=1 seek=100 conv=notrunc 2>/dev/null
expect fail 'twin-row4-3.tar.gz of the release differs from the list'
[ ! -e "$dir/.lab/evidence-release/twin-row4-3.tar.gz" ] || fail 'a file with a wrong sum was kept'

tree gone
rm "$release/break-row7-1.tar.gz"
expect fail 'cannot fetch break-row7-1.tar.gz'

tree eight
unlisted ' clean-row3-6.tar.gz$'
expect fail 'row 3 has 8 runs, want 9'

tree norow
unlisted '-row5-'
expect fail 'row 5 has 0 runs, want 9'

# One version in one answer, with the sum made to fit: only the judge can see it.
tree version
cp -R "$tmp/runs/clean-row3-6" "$dir/"
sed '/"round":0,"how":"get","name":"keep"/s/"version":"10"/"version":"999"/' \
  "$dir/clean-row3-6/b/observation.jsonl" >"$dir/changed"
! cmp -s "$dir/changed" "$dir/clean-row3-6/b/observation.jsonl" || fail 'the version was not changed'
mv "$dir/changed" "$dir/clean-row3-6/b/observation.jsonl"
tar -czf "$release/clean-row3-6.tar.gz" -C "$dir" clean-row3-6
listed clean-row3-6.tar.gz
expect fail 'row 3: verdict agree refuses these runs'

tree table
sed '/^## Row 3:/,/^## Row 4:/s/row3-7/row3-9/' "$tmp/TABLE.md" >"$dir/docs/TABLE.md"
expect fail '^row 3: judged again, not the same$' '^row 2: judged again, same$' '^row 4: judged again, same$' \
  'docs/TABLE.md is not what the judge writes'
sed 's/^| 9 |/| 9 (runs disagree) |/' "$tmp/TABLE.md" >"$dir/docs/TABLE.md"
expect fail '^row 9: judged again, not the same$' '^row 8: judged again, same$'
# A line that belongs to no row.
sed 's/three breaks/four breaks/' "$tmp/TABLE.md" >"$dir/docs/TABLE.md"
expect fail '^row 1: judged again, same$' 'docs/TABLE.md is not what the judge writes'
rm "$dir/docs/TABLE.md"
expect fail 'docs/TABLE.md is missing or empty'

# Archives that must not be unpacked. tar itself would not make most of them.
tree unsafe
bad=break-row1-0.tar.gz # the first on the list, so that the case ends at once
# refused PATTERN: the release now holds another file under the name of one, with its sum on the list.
refused() {
  listed "$bad"
  rm -f "$dir/.lab/evidence-release/$bad"
  expect fail "$1"
}
# packed KIND PATTERN: an archive with one entry of this kind.
packed() {
  python3 -I - "$1" "$release/$bad" "$tmp/outside" <<'PY'
import sys, tarfile
kind, path, outside = sys.argv[1:]
name, type_, link = {
    "absolute": (outside, tarfile.REGTYPE, ""),
    "dotdot": ("break-row1-0/../../../outside", tarfile.REGTYPE, ""),
    "beside": ("other/want.json", tarfile.REGTYPE, ""),
    "symlink": ("break-row1-0/want.json", tarfile.SYMTYPE, outside),
    "hardlink": ("break-row1-0/want.json", tarfile.LNKTYPE, outside),
}[kind]
with tarfile.open(path, "w:gz") as archive:
    member = tarfile.TarInfo(name)
    member.type, member.linkname = type_, link
    archive.addfile(member)
PY
  refused "$2"
}
packed absolute 'holds an absolute path'
packed dotdot 'holds a path with \.\.'
packed beside 'holds other/want.json, which is not in its folder'
packed symlink 'neither a file nor a folder'
packed hardlink 'neither a file nor a folder'
[ ! -e "$tmp/outside" ] || fail 'an archive wrote outside its folder'
echo 'not an archive' >"$release/$bad"
refused 'cannot be read as a packed folder'

[ ! -e "$tmp/failed" ] || exit 1
echo "lab/test-evidence.sh: pass"
