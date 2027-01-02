#!/usr/bin/env bash
# Start a fresh etcd and minus (and, with "all", a kube-apiserver), run a command, then stop everything.
# Usage: lab/run.sh etcd|all COMMAND...
# RUN_NAME and PORT_BASE (see env.sh) keep runs side by side apart. MINUS_FLAGS, split on spaces,
# adds flags to minus. With RUN_ID, minus writes its message log, as part A (etcd) or part B (all).
# COMPACTION is the API server's compaction interval (see apiserver.sh). MINUS_BIN is a minus that is
# built already, for many runs side by side. Without it, this script builds one.
#
# It exists so that every run is set up and torn down the same way. If it were wrong, a run could
# talk to a server left over from another run, or leave one behind.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"

refuse() { echo "$1" >&2; exit 2; }
mode=${1:-}
[[ $mode == etcd || $mode == all ]] && [ $# -ge 2 ] || refuse "usage: lab/run.sh etcd|all COMMAND..."
shift

# What minus is started with. Checked before anything is started or deleted.
minus_args=(-listen "127.0.0.1:$MINUS_PORT" -etcd "127.0.0.1:$ETCD_PORT" -requests requests.log)
if [ -n "${RUN_ID+set}" ]; then
  [[ $RUN_ID =~ ^[A-Za-z0-9._-]+$ ]] || refuse "RUN_ID '$RUN_ID': want letters, digits, dot, dash or underscore"
  part=A
  [ "$mode" = etcd ] || part=B
  minus_args+=(-log minus.jsonl -run "$RUN_ID" -part "$part")
fi
if [ -n "${MINUS_FLAGS+set}" ]; then
  [[ $MINUS_FLAGS == *[!\ ]* ]] || refuse "MINUS_FLAGS is set but empty: unset it for a run without a flag"
  # Quotes, tabs, newlines and the like would not mean here what they mean in a shell.
  odd='[!A-Za-z0-9 ._:/=-]'
  [[ $MINUS_FLAGS != *$odd* ]] || refuse "MINUS_FLAGS '$MINUS_FLAGS': only plain words split by spaces are understood"
  read -r -a flags <<<"$MINUS_FLAGS"
  for flag in "${flags[@]}"; do
    case ${flag%%=*} in
      -listen | --listen | -etcd | --etcd | -requests | --requests | -log | --log | -run | --run | -part | --part)
        refuse "MINUS_FLAGS: ${flag%%=*} is set by lab/run.sh, not by hand" ;;
    esac
  done
  minus_args+=("${flags[@]}")
fi
# Never a build in place of a program that was asked for: it would be another one than was meant.
if [ -n "${MINUS_BIN+set}" ]; then
  { [ -f "$MINUS_BIN" ] && [ -x "$MINUS_BIN" ]; } || refuse "MINUS_BIN '$MINUS_BIN': not a program"
fi

# Two runs in one folder would delete each other's files, even on different ports. The lock lies outside
# the folder, which is deleted below.
lock=$LAB/$RUN_NAME.lock
mkdir -p "$LAB"
if ! take_lock "$lock"; then
  echo "another run is using .lab/$RUN_NAME, or .lab cannot be written: pick another RUN_NAME (if none is, remove .lab/$RUN_NAME.lock)" >&2
  exit 1
fi
trap 'rm "$lock"' EXIT
# Later signals are ignored from the first one on: lab/rows.sh sends TERM until a run is gone, and one
# that arrived as cleanup began would end this script with its servers left running.
trap 'trap "" HUP INT TERM; exit 129' HUP
trap 'trap "" HUP INT TERM; exit 130' INT
trap 'trap "" HUP INT TERM; exit 143' TERM

# A server left over from elsewhere would answer in place of ours, so refuse to start.
for port in "$ETCD_PORT" "$ETCD_PEER_PORT" "$MINUS_PORT" "$API_PORT"; do
  if port_in_use "$port"; then echo "port $port is already in use" >&2; exit 1; fi
done
"$ROOT/lab/fetch.sh" envtest
rm -rf "$RUN"
mkdir -p "$RUN"
echo "$MINUS_PORT $API_PORT" >"$RUN/ports.txt" # apiserver.sh refuses to act under other ports
echo "$ETCD_PORT $ETCD_PEER_PORT" >"$RUN/etcd-ports.txt" # and etcd.sh under these

# start COMMAND...: run it in the background, at the head of its own process group, so that cleanup can
# stop it together with everything it started. Ctrl-C then reaches only this script, which does the rest.
start() {
  set -m
  "$@" &
  pids+=($!)
  set +m
}
# stop_group PID: SIGTERM to the whole group (a negative number), and time to finish: minus still
# has to write its end line. SIGKILL only if it does not go, and then the run fails.
# It leaves the exit status of PID in "ended".
stop_group() {
  local status=0
  # The redirects hide the shell's "Terminated" notes.
  if kill -- "-$1" 2>/dev/null; then
    for _ in $(seq 300); do kill -0 -- "-$1" 2>/dev/null || break; sleep 0.1; done
    if kill -9 -- "-$1" 2>/dev/null; then
      say "process group $1 did not stop on SIGTERM and was killed"
      status=1
    fi
  fi
  { wait "$1" && ended=0 || ended=$?; } 2>/dev/null
  return "$status"
}
pids=()         # what "start" started, in order
minus=""        # the one of them that is minus
etcd_started="" # set once etcd has been up
cleanup() {
  local status=$? i server
  trap '' HUP INT TERM
  trap '' PIPE; echo >/dev/null # no message may end this, nor one that failed before: see say
  : >"$RUN/stopping" || true # from here on the server scripts start nothing; the folder may be gone
  # Newest first. The command goes before the servers because it may be restarting one, and then
  # whichever server runs after that is the one to stop.
  for ((i = ${#pids[@]} - 1; i >= 0; i--)); do
    [ "${pids[i]}" = "$minus" ] || stop_group "${pids[i]}" || status=1
  done
  # A call run by hand may still hold a server's lock. It sees "stopping" and starts nothing.
  for server in apiserver etcd; do
    for _ in $(seq 1000); do kill -0 "$(readlink "$RUN/$server.lock")" 2>/dev/null || break; sleep 0.1; done
    rm -f "${RUN:?}/${server:?}.lock" # nobody alive holds it, or it has had 100s and more
  done
  # A wanted stop removes the pid file, so a number left there without its process is a server that died.
  if [ -f "$RUN/apiserver.pid" ] && ! kill -0 "$(cat "$RUN/apiserver.pid")" 2>/dev/null; then
    say "kube-apiserver ended before the run did"
    [ "$status" -ne 0 ] || status=1
  fi
  "$ROOT/lab/apiserver.sh" stop || status=1
  # minus and etcd must have lasted until now, and minus, which exits 0 on SIGTERM, must end well:
  # without them, or without the end line of its log, the run proves nothing.
  if [ -n "$minus" ]; then
    if ! kill -0 "$minus" 2>/dev/null; then
      say "minus ended before the run did"
      [ "$status" -ne 0 ] || status=1
    fi
    stop_group "$minus" || status=1
    if [ "$ended" -ne 0 ]; then
      say "minus ended with status $ended"
      [ "$status" -ne 0 ] || status=1
    fi
  fi
  # No pid file: etcd.sh stopped it, or a later start failed. A dead etcd is for "stop" to say.
  if [ -n "$etcd_started" ] && [ ! -f "$RUN/etcd.pid" ]; then
    say "etcd was stopped and not started again before the run ended"
    [ "$status" -ne 0 ] || status=1
  fi
  "$ROOT/lab/etcd.sh" stop || [ "$status" -ne 0 ] || status=1
  rm "$lock"
  [ "$status" -eq 0 ] || say "failed: logs are in .lab/$RUN_NAME"
  exit "$status"
}
trap cleanup EXIT

if [ -n "${MINUS_BIN+set}" ]; then
  cp "$MINUS_BIN" "$RUN/minus" # its own copy: it is started, and found by name, inside the run folder
else
  (cd "$ROOT" && go build -o "$RUN/minus" ./cmd/minus)
fi

# Ready means that our own server says in its own log that it listens (etcd.sh does the same). An
# answer on the port alone may come from another run's server, started while ours fails to bind.
# The whole line: when minus cannot bind, its error says "listening on ..." too.
minus_up() { grep -qE 'listening on [0-9.]+:[0-9]+$' minus.log; }

# wait_for NAME CHECK...: wait until CHECK passes, as long as the newest server stays alive.
wait_for() {
  local name=$1 pid=${pids[${#pids[@]} - 1]} end=$((SECONDS + 60))
  shift
  # Seconds, not tries: one try may take curl's whole limit.
  while [ "$SECONDS" -lt "$end" ]; do
    kill -0 "$pid" 2>/dev/null || break
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 0.2
  done
  echo "$name did not become ready" >&2
  tail -n 20 "$RUN/$name.log" >&2
  exit 1
}

# In the background, like the other starts, so that a signal reaches the traps at once.
start "$ROOT/lab/etcd.sh" start
wait $!
etcd_started=1

# minus runs inside the run folder and is named from there, so that no full path, and with it no home
# folder, gets into logs that we may publish.
here=$PWD
cd "$RUN"
start ./minus "${minus_args[@]}" >minus.log 2>&1
minus=${pids[${#pids[@]} - 1]}
wait_for minus minus_up
cd "$here"

# Both in the background so that a signal reaches the traps at once.
if [ "$mode" = all ]; then
  "$ROOT/lab/certs.sh"
  start "$ROOT/lab/apiserver.sh" start
  wait $!
fi

start "$@"
wait $!
