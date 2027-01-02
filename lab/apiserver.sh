#!/usr/bin/env bash
# Start, stop or restart the kube-apiserver of one run. Usage: lab/apiserver.sh start|stop|restart
# The run is the one of RUN_NAME and PORT_BASE (see env.sh), set up by lab/run.sh. COMPACTION is the
# compaction interval, 5m by default. The first start writes it to compaction.txt in the run folder,
# and a restart reads it there. The log is apiserver-1.log, after a restart apiserver-2.log. With
# RUN_ID, the first line of each log is "run ID", so that two runs cannot swap their logs.
#
# It exists so that there is one place that starts the API server, and so that run B can restart it
# from another process. If it were wrong, a restart could leave the old server answering, so that a
# run is judged on a restart that never happened.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
pidfile=$RUN/apiserver.pid

fail() { echo "$1" >&2; exit 1; }

# ours PID: is it this run's kube-apiserver? A number in an old pid file may belong to anything by
# now, also to the server of another run, so both of this run's ports must be on its command line.
ours() {
  local line
  line=$(command_of "$1") || fail "no answer from ps about process $1 of .lab/$RUN_NAME/apiserver.pid"
  [[ "$line " == \
    */kube-apiserver\ --etcd-servers=http://127.0.0.1:"$MINUS_PORT"\ *\ --secure-port="$API_PORT"\ * ]]
}

# One start, stop or restart at a time: two at once would lose track of which server is which.
# A link is made in one step, and it says who holds it, which run.sh reads.
lock() {
  ln -s $$ "$RUN/apiserver.lock" 2>/dev/null ||
    fail "a start, stop or restart of this run is under way (if not, remove .lab/$RUN_NAME/apiserver.lock)"
  trap 'rm -f "$LAB/$RUN_NAME/apiserver.lock"' EXIT
}

# gone PID SECONDS: wait until nothing is left of the process and its group. The process is asked
# too: bash has failed to make it a group of its own, and then an empty group says nothing
# ("child setpgid: Operation not permitted", seen in our runs). Seconds, not tries, which take
# longer on a busy machine: run B gives a whole restart three minutes (70 + 10 + 80
# here; a ps that does not answer can add 30, and a run that takes longer than it may fails).
gone() {
  local end=$((SECONDS + $2))
  while [ "$SECONDS" -lt "$end" ]; do
    kill -0 -- "-$1" 2>/dev/null || kill -0 "$1" 2>/dev/null || return 0
    sleep 0.1 || true # as in start: a signal to the whole group ends sleep too
  done
  return 1
}

# stop returns only when the server is really gone, so that the next one cannot be mistaken for it.
stop() {
  local pid
  [ -f "$pidfile" ] || return 0
  pid=$(cat "$pidfile")
  if ours "$pid"; then
    kill -- "-$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
    # While a client still watches, the server takes its whole request timeout of 60s to shut down
    # (seen in our runs). Give it that, so that its log ends the normal way.
    if ! gone "$pid" 70; then
      # "say": in the clean-up of run.sh a message that nobody can read must not end this here.
      say "kube-apiserver did not stop on SIGTERM, killing it"
      kill -9 -- "-$pid" 2>/dev/null || kill -9 "$pid" 2>/dev/null || true
      gone "$pid" 10 || fail "kube-apiserver (process $pid) is still running"
    fi
  elif kill -0 "$pid" 2>/dev/null; then
    say "process $pid is not this run's kube-apiserver, left alone"
  fi
  rm -f "$pidfile"
}

# wanted: false once a signal arrived or run.sh began to clean up.
interrupted=""
wanted() { [ -z "$interrupted" ] && [ ! -e "$RUN/stopping" ]; }

ready() { "$BIN/kubectl" get --raw /readyz --request-timeout=5s >/dev/null 2>&1; }

# start returns 0 only when the new server is ready. Otherwise it leaves no server behind.
start() {
  local interval log n=1 pid end
  [ -f "$RUN/pki/serving.crt" ] || fail "no run in .lab/$RUN_NAME: lab/run.sh all sets one up"
  if [ -f "$pidfile" ] && ours "$(cat "$pidfile")"; then fail "the kube-apiserver of this run is already running"; fi
  # Something else there would answer /readyz in place of the new server.
  if port_in_use "$API_PORT"; then fail "port $API_PORT is already in use"; fi
  if [ -f "$RUN/compaction.txt" ]; then
    interval=$(cat "$RUN/compaction.txt")
  else
    interval=${COMPACTION:-5m}
    echo "$interval" >"$RUN/compaction.txt"
  fi
  while [ -e "$RUN/apiserver-$n.log" ]; do n=$((n + 1)); done
  log=apiserver-$n.log
  wanted || fail "not starting kube-apiserver: the run is stopping"
  echo "starting kube-apiserver with compaction interval $interval, log .lab/$RUN_NAME/$log"

  # Inside the run folder, so that the log names no home folder. TZ=UTC because klog writes local
  # time without a zone, and the judge reads it as UTC. Its own process group, so that it outlives
  # this script and Ctrl-C does not reach it. No pipe of the caller's, or the caller would hang.
  cd "$RUN"
  # verdict wants this as the first line, and it is there before the server writes anything.
  { [ -z "${RUN_ID:-}" ] || echo "run $RUN_ID"; } >"$log"
  set -m
  TZ=UTC "../${BIN##*/}/kube-apiserver" --etcd-servers="http://127.0.0.1:$MINUS_PORT" \
    --etcd-compaction-interval="$interval" \
    --bind-address=127.0.0.1 --advertise-address=127.0.0.1 --endpoint-reconciler-type=none --secure-port="$API_PORT" \
    --tls-cert-file=pki/serving.crt --tls-private-key-file=pki/serving.key \
    --client-ca-file=pki/ca.crt --authorization-mode=RBAC \
    --service-account-issuer=https://lab.local --service-account-key-file=pki/sa.pub \
    --service-account-signing-key-file=pki/sa.key </dev/null >>"$log" 2>&1 &
  pid=$!
  set +m
  echo "$pid" >"$pidfile"

  # Seconds, not tries: see gone.
  end=$((SECONDS + 80))
  while wanted && kill -0 "$pid" 2>/dev/null && [ "$SECONDS" -lt "$end" ]; do
    if ready && kill -0 "$pid" 2>/dev/null; then return 0; fi
    sleep 0.2 || true # a signal to the whole group ends sleep too, and the server must still be stopped
  done
  stop
  wanted || fail "stopped kube-apiserver before it was ready: interrupted, or the run is stopping"
  echo "kube-apiserver did not become ready; the end of .lab/$RUN_NAME/$log:" >&2
  tail -n 20 "$log" >&2
  exit 1
}

trap 'interrupted=1' HUP INT TERM
case "${1:-} $#" in
  "start 1" | "stop 1" | "restart 1") ;;
  *) echo "usage: lab/apiserver.sh start|stop|restart" >&2; exit 2 ;;
esac
if [ ! -d "$RUN" ]; then
  [ "$1" = stop ] && exit 0
  fail "no run in .lab/$RUN_NAME: lab/run.sh all sets one up"
fi
# Under other ports than the run's, "ours" would not know the server: stop would forget it.
if [ -f "$RUN/ports.txt" ] && [ "$(cat "$RUN/ports.txt")" != "$MINUS_PORT $API_PORT" ]; then
  fail "the run in .lab/$RUN_NAME is on other ports: set the same PORT_BASE (or single ports) as at its start"
fi
lock
case $1 in
  start) start ;;
  stop) stop ;;
  restart)
    stop
    start ;;
esac
