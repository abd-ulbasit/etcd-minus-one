#!/usr/bin/env bash
# Check "lab/apiserver.sh stop" against stand-ins for kube-apiserver. lab/test.sh sources this and
# lends it "fail", "said", T, ROOT, LAB and ports.
#
# It exists to make a server that is slow or impossible to stop, which the real one is not on demand.
# If it were wrong, a restart could leave the old server answering.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

mkdir -p "$LAB/test-stale"
# starts PID: wait until it is the stand-in. A slow machine may still be running the bash before it.
starts() {
  until [[ $(ps -ww -p "$1" -o command= 2>/dev/null) == /x/kube-apiserver\ * ]]; do
    kill -0 "$1" 2>/dev/null || fail "a stand-in for kube-apiserver did not start"
    sleep 0.1
  done
}
stop_stale() { RUN_NAME=test-stale PORT_BASE=$ports "$ROOT/lab/apiserver.sh" stop >"$T/out" 2>&1; }

# A pid file may hold a number that by now is another run's kube-apiserver, or anything else. Both of
# the run's ports must be on its command line, so one of the two is not enough.
for both in "$((ports + 1)) 2" "1 $((ports + 3))"; do
  read -r etcd api_port <<<"$both"
  set -m
  bash -c "exec -a '/x/kube-apiserver --etcd-servers=http://127.0.0.1:$etcd --x --secure-port=$api_port' sleep 300" &
  other=$!
  set +m
  starts "$other"
  echo "$other" >"$LAB/test-stale/apiserver.pid"
  stop_stale || fail "stop failed on a stale pid"
  kill "$other" 2>/dev/null || fail "stop killed a kube-apiserver of other ports ($both)"
  { wait "$other" || true; } 2>/dev/null
done

# stand_in ON_TERM: a server of this run that got no process group of its own (bash has failed to
# make one). It does ON_TERM when it gets SIGTERM. $other is its number.
stand_in() {
  rm -f "$T/trapped"
  bash -c "exec -a '/x/kube-apiserver --etcd-servers=http://127.0.0.1:$((ports + 1)) --x --secure-port=$((ports + 3))' \
    bash -c 'trap \"$1\" TERM; : >\"$T/trapped\"; while :; do sleep 0.1; done'" >/dev/null 2>&1 &
  other=$!
  disown "$other" # or the shell prints a note when it is killed
  until [ -e "$T/trapped" ]; do
    kill -0 "$other" 2>/dev/null || fail "a stand-in for kube-apiserver did not start"
    sleep 0.1
  done
  echo "$other" >"$LAB/test-stale/apiserver.pid"
}
alive() { kill -0 "$other" 2>/dev/null; }
# ends TEXT: fail, and leave no stand-in behind.
ends() { kill -9 "$other" 2>/dev/null || true; fail "$1"; }

# A server that takes a while to stop: stop asks it with SIGTERM and returns only when it is gone.
stand_in "sleep 3; : >$T/asked; exit 0"
stop_stale || { cat "$T/out" >&2; ends "stop failed without a group"; }
! alive || ends "stop left a kube-apiserver without a process group"
[ -e "$T/asked" ] || fail "stop did not end a kube-apiserver without a process group with SIGTERM"

# A "ps" that a signal ended says nothing. That must not read as "another program": see command_of.
stand_in "exit 0"
echo 2 >"$T/ps-silent"
PATH="$T/ps:$PATH" stop_stale || { cat "$T/out" >&2; ends "stop failed because ps was ended by a signal"; }
[ "$(cat "$T/ps-silent")" = 0 ] || ends "stop did not ask ps three times"
! alive || ends "stop left a kube-apiserver because ps was ended by a signal"

# A server that ignores SIGTERM. stop waits 70 seconds for it. So that the test does not, stop gets a
# "sleep" that also moves its clock on, until it has sent SIGKILL.
hurried() ( # [deaf]: with "deaf", SIGKILL does not arrive either
  # shellcheck disable=SC2329 # apiserver.sh calls them
  kill() {
    if [ "$1" = -9 ]; then
      killed=1
      [ -z "${DEAF:-}" ] || return 0
    fi
    builtin kill "$@"
  }
  # shellcheck disable=SC2329
  sleep() {
    command sleep "$@"
    [ -n "${killed:-}" ] || SECONDS=$((SECONDS + 10))
  }
  export -f kill sleep
  DEAF=${1:-} stop_stale
)
stand_in ""
hurried || { cat "$T/out" >&2; ends "stop failed on a server that ignores SIGTERM"; }
! alive || ends "stop left a server that ignores SIGTERM"
said "did not stop on SIGTERM, killing it"

# A ps that never says anything: stop must fail and keep the pid file, which alone says what is left.
stand_in "exit 0"
echo 1000 >"$T/ps-silent"
! PATH="$T/ps:$PATH" hurried || ends "stop passed although ps said nothing"
said "no answer from ps about process $other"
alive || fail "stop ended a process that it knew nothing about"
[ -f "$LAB/test-stale/apiserver.pid" ] || ends "stop forgot a server that ps said nothing about"
kill -9 "$other"

stand_in ""
! hurried deaf || ends "stop passed although the server is still there"
said "process $other\) is still running"
[ -f "$LAB/test-stale/apiserver.pid" ] || fail "stop forgot a server that is still there"
kill -9 "$other"
rm -rf "$LAB/test-stale"
