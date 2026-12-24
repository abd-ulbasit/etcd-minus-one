#!/usr/bin/env bash
# Check that scripts/evidence.sh fails when it must, each time for its own reason. It runs a copy of the
# script in a small tree with a copy of the committed runs, and plants one mistake at a time. Without
# this, a script that compares nothing would leave make check green.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C

lab/fetch.sh rules
tmp=$(mktemp -d "${TMPDIR:-/tmp}/evidence-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

# tree NAME: a new tree in $dir with all that evidence.sh reads. Its runs are in $row.
tree() {
  dir=$tmp/$1 row=$tmp/$1/docs/evidence/row1
  mkdir -p "$dir/scripts" "$dir/lab" "$dir/docs/evidence" "$dir/.lab"
  cp scripts/evidence.sh "$dir/scripts/"
  cp lab/env.sh lab/fetch.sh "$dir/lab/"
  cp -R go.mod go.sum cmd internal "$dir/"
  cp -R docs/evidence/row1 "$row"
  cp -R .lab/kube-prometheus-stack-* "$dir/.lab/"
}

# expect pass|fail PATTERN...: run the script of $dir. The patterns make sure that it failed for the
# reason we planted and not for another one. A miss leaves a mark and the test goes on.
expect() {
  local want=$1 got=pass pattern ok=1
  shift
  "$dir/scripts/evidence.sh" >"$dir.out" 2>&1 || got=fail
  [ "$got" = "$want" ] || ok=''
  for pattern in "$@"; do grep -qE -- "$pattern" "$dir.out" || ok=''; done
  [ -n "$ok" ] && return
  touch "$tmp/failed"
  echo "evidence-test.sh: line ${BASH_LINENO[0]}: wanted $want with /$*/, got $got:" >&2
  tail -n 20 "$dir.out" >&2
}

# Linking the judge takes seconds too, so the cases that change only runs share one build of it.
go build -trimpath -o "$tmp/verdict" ./cmd/verdict
# built: from now on the script of $dir gets that build from a stand-in for go.
built() {
  mkdir "$dir/bin"
  # shellcheck disable=SC2016 # the new script expands $4, not this one
  printf '#!/bin/sh\ncp "%s" "$4"\n' "$tmp/verdict" >"$dir/bin/go"
  chmod +x "$dir/bin/go"
  export PATH=$dir/bin:$PATH
}

# One version in one answer of one committed run: the real judge has to see it. This takes it some
# seconds, so it runs beside the cases below.
version() {
  tree version
  built
  local file=$row/clean-4559ae0befcb/b/observation.jsonl.gz
  gunzip -c "$file" | sed '/"round":1,"how":"get","name":"keep"/s/"version":"211"/"version":"999"/' | gzip >"$dir/new.gz"
  mv "$dir/new.gz" "$file"
  expect fail '^\+refused: .*clean-4559ae0befcb: .*a get shows keep at version 999' 'the judge no longer says'
}

# How many folders there are is for the real judge to refuse. It does so before it judges anything.
counts() {
  tree counts
  built
  mkdir "$dir/away"
  mv "$row/break-0c8762e8073b" "$dir/away/"
  expect fail 'want exactly 9 folders, got 8'
  # A name the pattern *-* does not find.
  mv "$dir/away/break-0c8762e8073b" "$row/break_0c8762e8073b"
  expect fail 'break_0c8762e8073b is neither a run folder'
  mv "$row/break_0c8762e8073b" "$row/break-0c8762e8073b"
  # An empty folder, as a tenth.
  mkdir "$row/clean-000000000000"
  expect fail 'clean-000000000000 holds no run'
  cp -R "$row/clean-4559ae0befcb/." "$row/clean-000000000000/"
  expect fail 'want exactly 9 folders, got 10'
  # A name that starts with a dot is a folder too.
  mv "$row/clean-000000000000" "$row/.clean-000000000000"
  expect fail 'want exactly 9 folders, got 10'
  mv "$row/.clean-000000000000" "$dir/away/"
  mv "$row"/*-* "$dir/away/"
  expect fail 'want exactly 9 folders, got 0'
}

# What the script does with the answers needs no real judging. A stand-in for go "builds" a judge that
# repeats the committed texts, so these cases take no time.
texts() {
  tree texts
  mkdir "$dir/bin"
  cp "$row/table.txt" "$row/verdicts.txt" "$dir/bin/"
  cat >"$dir/bin/go" <<'GO'
#!/bin/sh
# Only "go build -trimpath -o FILE ./cmd/verdict" is asked for.
cat >"$4" <<'JUDGE'
#!/bin/sh
if [ "$1" = agree ]; then cat "$SAID/table.txt"; exit "${AGREE_EXIT:-0}"; fi
name=${2##*/}
awk -v name="== $name" '/^== / { on = $0 == name; next } on' "$SAID/verdicts.txt"
[ "$name" != "${CRASH:-}" ] || { echo 'planted crash' >&2; exit 2; }
exit "${RUN_EXIT:-0}"
JUDGE
chmod +x "$4"
GO
  chmod +x "$dir/bin/go"
  export SAID=$dir/bin PATH=$dir/bin:$PATH
  expect pass
  # What Finder leaves in a folder it has shown is not a mistake.
  : >"$row/.DS_Store"
  expect pass

  # The same words with a failed exit code are not a pass.
  AGREE_EXIT=1 expect fail 'verdict agree failed'
  RUN_EXIT=1 expect fail 'verdict run failed'
  CRASH=twin-a18d26050d1f expect fail 'planted crash' 'verdict run failed'

  sed 's/0 of 6 other runs/1 of 6 other runs/' "$SAID/table.txt" >"$row/table.txt"
  expect fail '^-.*1 of 6 other runs' 'table.txt: the judge no longer says'
  cp "$SAID/table.txt" "$row/table.txt"
  # One line of one timeline.
  sed 's/20m0.181s  restart/20m9s  restart/' "$SAID/verdicts.txt" >"$row/verdicts.txt"
  expect fail '^-.*20m9s  restart' 'verdicts.txt: the judge no longer says'
  { cat "$SAID/verdicts.txt" && echo '== break-000000000000'; } >"$row/verdicts.txt"
  expect fail '^-== break-000000000000' 'verdicts.txt: the judge no longer says'
  cp "$SAID/verdicts.txt" "$row/verdicts.txt"

  for text in table.txt verdicts.txt; do
    : >"$row/$text"
    expect fail "$text is missing or empty"
    rm "$row/$text"
    expect fail "$text is missing or empty"
    cp "$SAID/$text" "$row/$text"
  done
  expect pass
}

# The real compiler on a program that is not Go.
unbuildable() {
  tree unbuildable
  echo 'not Go' >"$dir/cmd/verdict/broken.go"
  expect fail 'broken.go' 'cmd/verdict does not build'
}

# Each in a shell of its own, so that they do not see each other's tree. Only a pid of ours is waited for.
version &
pid=$!
(counts)
(texts)
(unbuildable)
wait "$pid"
[ ! -e "$tmp/failed" ]
