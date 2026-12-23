#!/usr/bin/env bash
# Check the lab scripts on real servers. Usage: lab/test.sh
# It takes the eight ports from TEST_PORT_BASE (22210 by default) on localhost.
#
# It exists because every run is set up by these scripts. If they were wrong without a test noticing,
# a run could be judged without its flag, without its restart or without its minus, or leave a server.
set -euo pipefail
ports=${TEST_PORT_BASE:-22210} # not "base", which env.sh sets
self=$(cd "$(dirname "$0")" && pwd)/test.sh

fail() { echo "lab/test.sh: $1" >&2; exit 1; }

# The parts below run inside lab/run.sh, while its servers are up.
if [ $# -gt 0 ]; then
  # shellcheck source=lab/env.sh
  source "$(dirname "$0")/env.sh"
  api=$ROOT/lab/apiserver.sh
  server() { cat "$RUN/apiserver.pid" 2>/dev/null || true; }
  interval_is_5m() {
    [[ $(ps -ww -p "$(server)" -o command=) == *"--etcd-compaction-interval=5m "* ]] ||
      fail "the kube-apiserver does not run with the default compaction interval of 5m"
  }
  case $1 in
    api)
      [[ $(head -n 1 "$RUN/minus.jsonl") == *DELETE:/registry/configmaps/default/ghost* ]] ||
        fail "the run line of minus.jsonl does not have the flag"
      [ "$(cat "$RUN/compaction.txt")" = 5m ] || fail "compaction.txt does not say 5m"
      interval_is_5m
      # TZ is 12 hours behind UTC here, so a log in local time would start before the run did.
      at=$(grep -m1 -E '^[IWEF][0-9]{4} ' "$RUN/apiserver-1.log" | cut -c2-14)
      [[ ! $at < $SINCE ]] || fail "apiserver-1.log starts at $at, before $SINCE: it is not in UTC"

      old=$(server)
      "$api" restart
      [ "$(server)" != "$old" ] || fail "restart left the old kube-apiserver running"
      [ -s "$RUN/apiserver-2.log" ] || fail "restart wrote no apiserver-2.log"
      interval_is_5m

      # A second restart while one is under way must be refused and leave the first alone.
      old=$(server)
      "$api" restart & first=$!
      while [ "$(server)" = "$old" ] && kill -0 "$first" 2>/dev/null; do sleep 0.05; done
      kill -STOP "$first"
      second=0
      "$api" restart || second=$?
      kill -CONT "$first"
      wait "$first" || fail "the first of two restarts failed"
      [ "$second" -ne 0 ] || fail "a second restart ran while the first was under way"
      "$BIN/kubectl" get --raw /readyz >/dev/null || fail "no kube-apiserver answers after two restarts"
      kill -0 "$(server)" || fail "apiserver.pid is gone or stale after two restarts"

      # A restart that outlives the command, as one typed by hand may: cleanup must still stop all.
      old=$(server)
      set -m
      "$api" restart >"$T/late.log" 2>&1 &
      set +m
      while [ "$(server)" = "$old" ] && kill -0 $! 2>/dev/null; do sleep 0.05; done ;;
    kill-minus) pkill -9 -f "minus -listen 127.0.0.1:$MINUS_PORT " && sleep 1 ;;
    kill-etcd) pkill -9 -f "etcd --data-dir=etcd-data --listen-client-urls=http://127.0.0.1:$ETCD_PORT " && sleep 1 ;;
    fail-minus-at-stop)
      # A stopped minus cannot act on SIGTERM. It is killed once cleanup has begun, so that it is
      # still there when cleanup looks, and then ends badly, as when it cannot write its end line.
      pid=$(pgrep -f "minus -listen 127.0.0.1:$MINUS_PORT ")
      kill -STOP "$pid"
      set -m
      (while [ ! -e "$RUN/stopping" ]; do sleep 0.1; done; sleep 2; kill -9 "$pid") >/dev/null 2>&1 & ;;
    hold) # stay inside the run until the outer test has seen enough
      : >"$T/in.$$"
      while [ ! -e "$T/release" ]; do sleep 0.1; done ;;
  esac
  exit 0
fi

# Nothing left in the shell may change what is tested.
unset RUN_NAME PORT_BASE ETCD_PORT ETCD_PEER_PORT MINUS_PORT API_PORT MINUS_FLAGS RUN_ID COMPACTION
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
T=$(mktemp -d)
export T
trap ': >"$T/release"; rm -rf "$T"' EXIT

free() { # PORT_BASE: nothing may be left on its four ports
  for port in "$1" $(($1 + 1)) $(($1 + 2)) $(($1 + 3)); do
    ! port_in_use "$port" || fail "a server is left on port $port"
  done
}
free "$ports"
free $((ports + 4))

# refused STATUS SETTING: run.sh must refuse with this status and start nothing.
refused() {
  local status=0
  env RUN_NAME=test-refused PORT_BASE="$ports" "$2" "$ROOT/lab/run.sh" etcd true >"$T/out" 2>&1 || status=$?
  [ "$status" -eq "$1" ] || { cat "$T/out" >&2; fail "$2: exit $status, want $1"; }
}
refused 2 RUN_NAME=../out
refused 2 RUN_NAME=run.lock
refused 2 PORT_BASE=08
refused 2 "RUN_ID=a b"
refused 2 MINUS_FLAGS=
refused 2 MINUS_FLAGS=-listen=127.0.0.1:1
refused 2 "MINUS_FLAGS=-skip-change='x'"
mkdir -p "$LAB/test-refused.lock" # as taken by a run that has not yet written anything
refused 1 RUN_NAME=test-refused
rmdir "$LAB/test-refused.lock"

# A pid file may hold a number that by now is another run's kube-apiserver, or anything else.
mkdir -p "$LAB/test-stale"
set -m
bash -c 'exec -a "/x/kube-apiserver --etcd-servers=http://127.0.0.1:1 --secure-port=2" sleep 300' &
other=$!
set +m
sleep 1
echo "$other" >"$LAB/test-stale/apiserver.pid"
RUN_NAME=test-stale PORT_BASE=$ports "$ROOT/lab/apiserver.sh" stop >"$T/out" 2>&1 || fail "stop failed on a stale pid"
kill "$other" 2>/dev/null || fail "stop killed a process that is not this run's kube-apiserver"
{ wait "$other" || true; } 2>/dev/null
rm -rf "$LAB/test-stale"

# A whole run with a flag, restarts and all.
SINCE=$(date -u +'%m%d %H:%M:%S')
export SINCE
RUN_NAME=test-api PORT_BASE=$ports RUN_ID=test TZ=Etc/GMT+12 \
  MINUS_FLAGS="-late=1s -skip-change=DELETE:/registry/configmaps/default/ghost" \
  "$ROOT/lab/run.sh" all "$self" api || fail "the run with a flag and restarts failed"
[[ $(tail -n 1 "$LAB/test-api/minus.jsonl") == *'"end"'* ]] || fail "minus.jsonl has no end line"
[ ! -e "$LAB/test-api/apiserver.pid" ] || fail "apiserver.pid is left after the run"
free "$ports"

# A run whose servers did not last, or whose minus ended badly, must fail.
for part in kill-minus kill-etcd fail-minus-at-stop; do
  if RUN_NAME=test-dies PORT_BASE=$ports RUN_ID=test "$ROOT/lab/run.sh" etcd "$self" "$part" >"$T/out" 2>&1; then
    fail "$part: the run passed"
  fi
  free "$ports"
done

# together NAME BASE NAME BASE: two runs started at once, which share a folder or ports. Exactly one
# may get as far as its command.
together() {
  local a b passed=0
  rm -f "$T"/in.* "$T/release"
  RUN_NAME=$1 PORT_BASE=$2 "$ROOT/lab/run.sh" etcd "$self" hold >"$T/a" 2>&1 & a=$!
  RUN_NAME=$3 PORT_BASE=$4 "$ROOT/lab/run.sh" etcd "$self" hold >"$T/b" 2>&1 & b=$!
  while kill -0 "$a" 2>/dev/null && kill -0 "$b" 2>/dev/null; do
    [ "$(find "$T" -name 'in.*' | wc -l)" -lt 2 ] || break
    sleep 0.1
  done
  : >"$T/release"
  wait "$a" && passed=$((passed + 1))
  wait "$b" && passed=$((passed + 1))
  [ "$passed" -eq 1 ] || { cat "$T/a" "$T/b" >&2; fail "$passed of the runs $1:$2 and $3:$4 passed, want 1"; }
  free "$2"
  free "$4"
}
together test-one "$ports" test-one $((ports + 4))
together test-one "$ports" test-two "$ports"
rm -rf "$LAB"/test-{api,dies,one,two}
echo "lab/test.sh: pass"
