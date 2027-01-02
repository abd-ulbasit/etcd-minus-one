#!/usr/bin/env bash
# Check lab/cluster/up.sh and down.sh.
# Usage: lab/test-cluster.sh        on real clusters: needs Docker, Go, jq and about 10 minutes
#        lab/test-cluster.sh quick  what needs only jq, with stand-ins for the rest: "make baseline" runs it
# Do not start the quick one with "&" from a script: SIGINT is then ignored, and a check of it fails.
# The whole of it is not part of "make check" or "make baseline". It makes and removes clusters
# named em1-tc-*, and one container that stands for another project's. Volumes are compared before and
# after, so nothing else should make Docker volumes meanwhile. The whole of it may remove the
# containers em1-tc-foreign-control-plane and volume and network em1-tc-left of another checkout on the
# same Docker, and end any kind that makes a cluster em1-tc-sig, also one of another checkout.
# The log of minus and the audit log are compared by time, so the clock must not be set meanwhile. Lima,
# which Colima is made of, may set its machine's clock at any time (pkg/hostagent/timesync.go in Lima
# 2.3.0). So waiting does not help: run the whole of it on Linux, such as a runner of GitHub.
#
# It exists because every run in a cluster is set up by these scripts. If they were wrong without a
# test noticing, a run could go around minus, lack half of its audit log, or leave a cluster behind.
set -euo pipefail
# Some plants end a shell or a program by a crash or by SIGQUIT, on purpose. On a runner of GitHub,
# once kind has made a cluster, each then leaves a file "core" in the folder it ran in, which is this
# repository, with the memory of the shell in it.
ulimit -c 0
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
  # Until it has its new name. The limit of 10 s is met only if it never gets it.
  for _ in $(seq 200); do
    [[ $(ps -ww -p "$other" -o command=) != "lab/cluster/up.sh tc-q"* ]] || break
    sleep 0.05
  done
  echo "$other" >"$LAB/cluster-tc-q.lock"
  exits 1 "still runs" "$down" tc-q
  # The same with a ps that says nothing twice, as if a signal had ended it, and with one that never
  # says anything: a "sleep" moves the clock on.
  mkdir -p "$T/silent"
  # shellcheck disable=SC2016 # the stand-in expands it
  printf '#!/bin/sh\nleft=$(cat "%s")\n[ "$left" -gt 0 ] || exec "%s" "$@"\necho $((left - 1)) >"%s"\nexit 143\n' \
    "$T/left" "$(command -v ps)" "$T/left" >"$T/silent/ps"
  chmod +x "$T/silent/ps"
  echo 2 >"$T/left"
  exits 1 "still runs" env PATH="$T/silent:$PATH" "$down" tc-q
  echo 1000 >"$T/left"
  # shellcheck disable=SC2329 # down.sh calls it
  (sleep() { SECONDS=$((SECONDS + 10)); }
    export -f sleep
    exits 1 "no answer from ps about process $other" env PATH="$T/silent:$PATH" "$down" tc-q)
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

# shellcheck source=lab/test-cluster-stop.sh
source "$ROOT/lab/test-cluster-stop.sh"
# One test at a time in a folder: two would remove each other's files.
mkdir -p "$LAB"
lock=$LAB/test-cluster.lock
trap '' HUP INT QUIT TERM # between taking the lock and setting the ways out
take_lock "$lock" || bad "another lab/test-cluster.sh runs in this folder (if not, remove .lab/test-cluster.lock)"
trap 'leave $?' EXIT
# As in up.sh: a signal at any place, also at the start of the way out, goes the whole of it.
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; leave 129' HUP
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; leave 130' INT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; leave 131' QUIT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; leave 143' TERM
rm -rf "$T" "$LAB/cluster-tc-q.lock"
mkdir -p "$T"
# shellcheck source=lab/test-cluster-quick.sh
source "$ROOT/lab/test-cluster-quick.sh"
# shellcheck source=lab/test-cluster-standin.sh
source "$ROOT/lab/test-cluster-standin.sh"
# shellcheck source=lab/test-cluster-standin-signal.sh
source "$ROOT/lab/test-cluster-standin-signal.sh"
# shellcheck source=lab/test-cluster-standin-down.sh
source "$ROOT/lab/test-cluster-standin-down.sh"
# shellcheck source=lab/test-cluster-standin-unread.sh
source "$ROOT/lab/test-cluster-standin-unread.sh"
# shellcheck source=lab/test-cluster-audit.sh
source "$ROOT/lab/test-cluster-audit.sh"
# no_core: no core file was written in this checkout since the test began.
no_core() {
  local found
  found=$(find "$ROOT" -type f \( -name core -o -name 'core.[0-9]*' \) -newer "$T/began")
  [ -z "$found" ] || bad "a core file was left: $found"
}
quick_all() {
  local cluster
  : >"$T/began"
  quick
  quick_audit
  set -m # as in quick_cluster: with job control, or it would ignore SIGINT and SIGQUIT
  quick_cluster & # side by side with quick_up: it has its own folder
  cluster=$!
  set +m
  quick_up
  wait "$cluster" || bad "a check with the cluster of stand-ins failed"
  "$ROOT/lab/test-cluster-run.sh" # lab/cluster/run.sh, with stand-ins for up.sh and down.sh
  no_core
  : >"$T/core" # a plant: the check sees a file of that name
  caught "a core file was left" no_core
  rm "$T/core"
}
case "$*" in
  quick) quick_all; echo "quick checks passed"; exit 0 ;;
  "") quick_all ;;
  *) bad "usage: lab/test-cluster.sh [quick]" ;;
esac
# shellcheck source=lab/test-cluster-real.sh
source "$ROOT/lab/test-cluster-real.sh"
# shellcheck source=lab/test-cluster-signal.sh
source "$ROOT/lab/test-cluster-signal.sh"
echo "all checks of lab/test-cluster.sh passed"
