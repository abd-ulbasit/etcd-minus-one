#!/usr/bin/env bash
# Start, stop, copy and put back the etcd of one run.
# Usage: lab/etcd.sh start|stop|copy|put-back old|put-back now
# The run is the one of RUN_NAME and PORT_BASE (see env.sh), set up by lab/run.sh. "copy" stops etcd,
# copies its data folder and starts it. "put-back old" stops it, puts that copy in place and starts
# it. "put-back now" makes a new copy first. Each start has its own log: etcd-1.log, etcd-2.log, and
# so on. A return means that the new etcd answers, not that minus has connected to it again.
#
# It exists so that there is one place that starts and stops etcd, also in the middle of a run. If it
# were wrong, the wrong data could be put back, or a dead or old etcd could pass for the new one, and
# a run would be judged on something that never happened.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
pidfile=$RUN/etcd.pid

fail() { echo "$1" >&2; exit 1; }

# ours PID: is it this run's etcd? As in apiserver.sh, both of its ports must be on the command line.
ours() {
  local line
  line=$(command_of "$1") || fail "ps says nothing about process $1 of .lab/$RUN_NAME/etcd.pid, which is there"
  [[ "$line " == */etcd\ --data-dir=etcd-data\ \
--listen-client-urls=http://127.0.0.1:"$ETCD_PORT"\ *\ --listen-peer-urls=http://127.0.0.1:"$ETCD_PEER_PORT"\ * ]]
}

# One call at a time: two at once could copy the folder of a running etcd. See apiserver.sh.
lock() {
  ln -s $$ "$RUN/etcd.lock" 2>/dev/null ||
    fail "a start, stop, copy or put-back of this run is under way (if not, remove .lab/$RUN_NAME/etcd.lock)"
  trap 'rm -f "${LAB:?}/${RUN_NAME:?}/etcd.lock"' EXIT
}

# gone PID SECONDS: wait until nothing is left of the process and its group. See apiserver.sh.
gone() {
  local end=$((SECONDS + $2))
  while [ "$SECONDS" -lt "$end" ]; do
    kill -0 -- "-$1" 2>/dev/null || kill -0 "$1" 2>/dev/null || return 0
    sleep 0.1 || true # a signal to the whole group ends sleep too
  done
  return 1
}

# end_process PID: stop it and remove the pid file. It fails if SIGTERM was not enough.
end_process() {
  local killed=""
  kill -- "-$1" 2>/dev/null || kill "$1" 2>/dev/null || true
  if ! gone "$1" 30; then
    kill -9 -- "-$1" 2>/dev/null || kill -9 "$1" 2>/dev/null || true
    gone "$1" 10 || fail "etcd (process $1) is still running"
    killed=1
  fi
  rm -f "${pidfile:?}"
  [ -z "$killed" ] || fail "etcd (process $1) did not stop on SIGTERM and was killed"
}

# Only a wanted stop removes the pid file. A number left there without its etcd is one that died, and
# it must not be replaced: the file stays, so that every later call and the end of the run fail too.
alive_or_fail() { # PID
  ours "$1" || fail "etcd ended before the run did: process $1 of .lab/$RUN_NAME/etcd.pid is not this run's etcd"
}

stop() {
  local pid
  [ -f "$pidfile" ] || return 0
  pid=$(cat "$pidfile")
  alive_or_fail "$pid"
  end_process "$pid"
}

# wanted: false once a signal arrived or run.sh began to clean up.
interrupted=""
wanted() { [ -z "$interrupted" ] && [ ! -e "$RUN/stopping" ]; }

# Ready means that the new server says in its own log that it listens. The log of an earlier start
# says so too, and an answer on the port alone may come from another run's etcd.
# The limit on curl: an etcd that waits for its data folder, because another one has it open, takes a
# request and never answers. A run on GitHub hung like that and was cancelled after 17 minutes:
# https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/51473102197
ready() { # LOG
  grep -q '"ready to serve client requests"' "$1" &&
    curl -fsS --max-time 5 "http://127.0.0.1:$ETCD_PORT/health" >/dev/null 2>&1
}

# start returns 0 only when the new etcd answers. Otherwise it leaves no server behind.
start() {
  local n=1 log pid end
  if [ -f "$pidfile" ]; then
    alive_or_fail "$(cat "$pidfile")"
    fail "the etcd of this run is already running"
  fi
  while [ -e "etcd-$n.log" ]; do n=$((n + 1)); done
  log=etcd-$n.log
  # After the first start, a missing folder would make etcd begin with an empty store, without a word.
  [ "$n" -eq 1 ] || [ -d etcd-data/member ] || fail "not starting etcd: .lab/$RUN_NAME/etcd-data is gone"
  wanted || fail "not starting etcd: the run is stopping, or this was interrupted"

  # Its own process group, so that it outlives this script and Ctrl-C does not reach it. No pipe of
  # the caller's, or the caller would hang. etcd logs its command line, so it names no home folder.
  set -m
  "../${BIN##*/}/etcd" --data-dir=etcd-data \
    --listen-client-urls="http://127.0.0.1:$ETCD_PORT" --advertise-client-urls="http://127.0.0.1:$ETCD_PORT" \
    --listen-peer-urls="http://127.0.0.1:$ETCD_PEER_PORT" \
    --initial-advertise-peer-urls="http://127.0.0.1:$ETCD_PEER_PORT" \
    --initial-cluster="default=http://127.0.0.1:$ETCD_PEER_PORT" </dev/null >"$log" 2>&1 &
  pid=$!
  set +m
  echo "$pid" >"$pidfile"

  # Seconds, not tries: one try may take curl's whole limit.
  end=$((SECONDS + 60))
  while wanted && kill -0 "$pid" 2>/dev/null && [ "$SECONDS" -lt "$end" ]; do
    if ready "$log" && kill -0 "$pid" 2>/dev/null; then return 0; fi
    sleep 0.2 || true # a signal to the whole group ends sleep too, and etcd must still be stopped
  done
  end_process "$pid"
  wanted || fail "stopped etcd before it was ready: interrupted, or the run is stopping"
  echo "etcd did not become ready; the end of .lab/$RUN_NAME/$log:" >&2
  tail -n 20 "$log" >&2
  exit 1
}

# replace FROM TO: make TO a copy of FROM. It is built under another name and moved into place, so
# that a copy that failed half way does not look whole. FROM must be the folder of a stopped etcd.
replace() {
  rm -rf "${2:?}.partial"
  cp -R "$1" "$2.partial" || fail "copying $1 to $2 failed"
  rm -rf "${2:?}"
  mv "$2.partial" "$2"
}

trap 'interrupted=1' HUP INT TERM
case "$*" in
  start | stop | copy | "put-back old" | "put-back now") ;;
  *) echo "usage: lab/etcd.sh start|stop|copy|put-back old|put-back now" >&2; exit 2 ;;
esac
if [ ! -f "$RUN/etcd-ports.txt" ]; then
  [ "$*" = stop ] && exit 0
  fail "no run in .lab/$RUN_NAME: lab/run.sh sets one up"
fi
# Under other ports than the run's, "ours" would not know the server.
[ "$(cat "$RUN/etcd-ports.txt")" = "$ETCD_PORT $ETCD_PEER_PORT" ] ||
  fail "the run in .lab/$RUN_NAME is on other ports: set the same PORT_BASE (or single ports) as at its start"
lock
cd "$RUN" # everything below is named from here, so that no message or log holds a home folder
case "$*" in
  start) start ;;
  stop) stop ;;
  copy)
    stop
    replace etcd-data etcd-copy
    start ;;
  "put-back old")
    # Before the stop: a call that cannot work must leave etcd alone.
    [ -d etcd-copy ] || fail "no copy to put back in .lab/$RUN_NAME: lab/etcd.sh copy makes one"
    stop
    replace etcd-copy etcd-data
    start ;;
  "put-back now")
    stop
    replace etcd-data etcd-copy
    replace etcd-copy etcd-data
    start ;;
esac
