#!/usr/bin/env bash
# Check lab/cluster/up.sh and down.sh.
# Usage: lab/test-cluster.sh        on real clusters: needs Docker, Go, jq and about 10 minutes
#        lab/test-cluster.sh quick  what needs none of that, with stand-ins: "make baseline" runs it
# The whole of it is not part of "make check" or "make baseline". It makes and removes clusters
# named em1-tc-*, and one container that stands for another project's. Volumes are compared before and
# after, so nothing else should make Docker volumes meanwhile.
#
# It exists because every run in a cluster is set up by these scripts. If they were wrong without a
# test noticing, a run could go around minus, lack half of its audit log, or leave a cluster behind.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
up=$ROOT/lab/cluster/up.sh down=$ROOT/lab/cluster/down.sh
T=$LAB/test-cluster

bad() { echo "lab/test-cluster.sh: $1" >&2; exit 1; }
said() { grep -qE -- "$1" "$T/out" || { cat "$T/out" >&2; bad "the output does not say: $1"; }; }
# exits STATUS TEXT COMMAND...: the command ends with STATUS and says TEXT.
exits() {
  local want=$1 text=$2 status=0
  shift 2
  "$@" >"$T/out" 2>&1 || status=$?
  [ "$status" -eq "$want" ] || { cat "$T/out" >&2; bad "exit $status, want $want: $*"; }
  said "$text"
}
# caught TEXT CHECK...: a check of this test, on a planted mistake, must fail and say TEXT.
caught() {
  local text=$1
  shift
  if ("$@") >"$T/caught" 2>&1; then cat "$T/caught" >&2; bad "the planted mistake was not caught: $*"; fi
  grep -qE -- "$text" "$T/caught" || { cat "$T/caught" >&2; bad "$* fails, but does not say: $text"; }
  echo "plant caught by $1: $(grep -E -- "$text" "$T/caught" | head -n 1 | head -c 400)"
}
refused_up() { exits "$@"; [ ! -e "$LAB/cluster-tc-q.lock" ] || bad "a refused up.sh left a lock"; }

# What needs no Docker. "docker" is a stand-in here, which writes down that it was asked and fails.
quick() {
  mkdir -p "$T/fake" "$T/mac" "$T/home"
  printf '#!/bin/sh\necho "$@" >>"%s"\nexit 1\n' "$T/docker.calls" >"$T/fake/docker"
  # shellcheck disable=SC2016 # the stand-in expands it
  printf '#!/bin/sh\n[ "$1" = -s ] && echo Darwin || echo arm64\n' >"$T/mac/uname"
  chmod +x "$T/fake/docker" "$T/mac/uname"
  local PATH=$T/fake:$PATH name
  export PATH
  for name in "" A ../x -a a- a.b; do
    exits 2 "cluster name" "$up" "$name"
    exits 2 "cluster name" "$down" "$name"
  done
  exits 2 "usage" "$up"
  exits 2 "usage" "$down" a b
  refused_up 2 "set by up.sh" "$up" tc-q -listen=127.0.0.1:1
  refused_up 2 "set by up.sh" "$up" tc-q -late=1s --run=x
  refused_up 2 "plain words" "$up" tc-q "-skip-change='x'"
  refused_up 2 "plain words" "$up" tc-q "-late=1s -part=A"
  refused_up 2 "RUN_ID" env RUN_ID="a b" "$up" tc-q

  # The same name twice: a lock that is there is not ours to take or to remove.
  mkdir -p "$LAB" && echo 0 >"$LAB/cluster-tc-q.lock"
  exits 1 "the name tc-q is in use" "$up" tc-q
  [ "$(cat "$LAB/cluster-tc-q.lock")" = 0 ] || bad "a refused up.sh touched the lock"
  echo "plant caught, the same name twice: $(cat "$T/out")"
  rm "$LAB/cluster-tc-q.lock"
  [ ! -e "$T/docker.calls" ] || bad "Docker was asked before a refusal: $(cat "$T/docker.calls")"

  # down.sh while up.sh of that name still runs, here a stand-in that looks like it.
  echo "stand-in" >"$T/out"
  bash -c 'exec -a "lab/cluster/up.sh tc-q" sleep 60' &
  local other=$!
  sleep 0.5
  echo "$other" >"$LAB/cluster-tc-q.lock"
  exits 1 "still runs" "$down" tc-q
  { kill "$other" && wait "$other"; } 2>/dev/null || true
  rm "$LAB/cluster-tc-q.lock"

  # A made-up Mac, and a home folder that does not hold the log folder. With the real one as home, the
  # same call gets on to Docker, so it is the place of the folder that was refused.
  refused_up 2 "outside the home folder" env PATH="$T/mac:$PATH" HOME="$T/home" "$up" tc-q
  echo "plant caught, the log folder outside the home folder: $(cat "$T/out")"
  [ ! -e "$T/docker.calls" ] || bad "Docker was asked although the folder was refused"
  refused_up 1 "cannot ask Docker" env PATH="$T/mac:$PATH" HOME="$ROOT" "$up" tc-q
  [ -s "$T/docker.calls" ] || bad "the stand-in for Docker was not asked"
}

rm -rf "$T"
mkdir -p "$T"
# shellcheck source=lab/test-cluster-quick.sh
source "$ROOT/lab/test-cluster-quick.sh"
case "$*" in
  quick) quick; quick_up; echo "quick checks passed"; exit 0 ;;
  "") quick; quick_up ;;
  *) bad "usage: lab/test-cluster.sh [quick]" ;;
esac
# shellcheck source=lab/test-cluster-audit.sh
source "$ROOT/lab/test-cluster-audit.sh"
# shellcheck source=lab/test-cluster-real.sh
source "$ROOT/lab/test-cluster-real.sh"
# shellcheck source=lab/test-cluster-signal.sh
source "$ROOT/lab/test-cluster-signal.sh"
echo "all checks of lab/test-cluster.sh passed"
