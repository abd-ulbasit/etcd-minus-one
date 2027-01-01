#!/usr/bin/env bash
# Check lab/etcd.sh on a real etcd. lab/test.sh sources this and lends it "fail", "said", "free",
# T, ROOT, LAB and ports. Run inside lab/run.sh with the name of a case, it is that case.
#
# It exists because row 7 puts an older copy of etcd's data back. If lab/etcd.sh were wrong without a
# test noticing, the wrong data could be put back, a dead etcd could be replaced, or one left running.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  set -euo pipefail
  # shellcheck source=lab/env.sh
  source "$(dirname "$0")/env.sh"
  fail() { echo "lab/test-etcd.sh: $1" >&2; exit 1; }
  etcd=$ROOT/lab/etcd.sh
  server() { cat "$RUN/etcd.pid"; }
  # etcd's JSON API: keys and values are base64.
  # The limit only ends a hang: a busy machine may take long.
  kv() { curl -fsS --max-time 60 "http://127.0.0.1:$ETCD_PORT/v3/kv/$1" -d "$2"; }
  put() { kv put "{\"key\":\"$1\",\"value\":\"dg==\"}" >/dev/null || fail "writing key $1 failed"; }
  # No answer is not the same as no key: "! has" must not pass because etcd is silent.
  has() {
    local out
    out=$(kv range "{\"key\":\"$1\"}") || fail "reading key $1 failed"
    [[ $out == *'"count":"1"'* ]]
  }
  # shellcheck disable=SC2329 # "refused" calls it
  absent() (! has "$1") # in a subshell, so that "refused" can catch the failure of "has"
  revision() { kv range '{"key":"YQ=="}' | grep -o '"revision":"[0-9]*"'; }
  # stub NAME SCRIPT: a "cp" that does SCRIPT first, in $T/NAME. etcd.sh copies while etcd is down.
  stub() {
    mkdir -p "$T/$1"
    printf '#!/usr/bin/env bash\nREAL_CP=%q\n%s\n' "$(command -v cp)" "$2" >"$T/$1/cp"
    chmod +x "$T/$1/cp"
  }
  # refused TEXT COMMAND...: COMMAND must fail and say TEXT.
  refused() {
    local text=$1
    shift
    ! "$@" >"$T/verb.log" 2>&1 || fail "passed, but must be refused: $*"
    grep -q -- "$text" "$T/verb.log" || { cat "$T/verb.log" >&2; fail "$* does not say: $text"; }
  }
  unchanged() { # PID
    { [ "$(server)" = "$1" ] && kill -0 "$1"; } || fail "a refused call touched etcd"
  }
  case $1 in
    copies)
      # Every copy here is made by a "cp" that fails while etcd still answers.
      stub down "! (exec 3<>/dev/tcp/127.0.0.1/$ETCD_PORT) 2>/dev/null || exit 1; exec \"\$REAL_CP\" \"\$@\""
      export PATH="$T/down:$PATH"
      first=$(server)
      put YmVmb3Jl # "before"
      # With a "curl" that always succeeds, only the log of the new etcd can say that it is ready.
      mkdir "$T/yes" && printf '#!/bin/sh\nexit 0\n' >"$T/yes/curl" && chmod +x "$T/yes/curl"
      PATH="$T/yes:$PATH" "$etcd" copy
      grep -q '"ready to serve client requests"' "$RUN/etcd-2.log" || fail "copy returned before the new etcd was ready"
      [ "$(server)" != "$first" ] || fail "copy did not restart etcd"
      put b2xk # "old": written after the copy, so putting it back loses it
      "$etcd" put-back old
      has YmVmb3Jl || fail "put-back old lost a key written before the copy"
      ! has b2xk || fail "put-back old kept a key written after the copy"
      put bmV3 # "new": put-back now copies first, so it stays
      "$etcd" put-back now
      has bmV3 || fail "put-back now lost a key written before it"
      "$etcd" put-back old
      has bmV3 || fail "put-back now did not make a new copy"
      for n in 1 2 3 4 5; do
        grep -q '"ready to serve client requests"' "$RUN/etcd-$n.log" || fail "start $n has no log of its own"
      done ;;
    refusals)
      old=$(server)
      refused "no copy to put back" "$etcd" put-back old
      unchanged "$old"
      refused "already running" "$etcd" start
      unchanged "$old"
      refused "same PORT_BASE" env -u PORT_BASE "$etcd" stop
      unchanged "$old"
      refused "usage:" "$etcd" put-back
      # A second call while one is under way, here held at its copying.
      stub held ": >'$T/in-cp'; while [ ! -e '$T/go' ]; do sleep 0.1; done; exec \"\$REAL_CP\" \"\$@\""
      PATH="$T/held:$PATH" "$etcd" copy >"$T/first.log" 2>&1 &
      one=$!
      while [ ! -e "$T/in-cp" ] && kill -0 "$one" 2>/dev/null; do sleep 0.1; done
      refused "is under way" "$etcd" copy
      : >"$T/go"
      wait "$one" || { cat "$T/first.log" >&2; fail "the first of two calls failed"; } ;;
    half-copy)
      # shellcheck disable=SC2016 # the stand-in expands it, not this script
      stub half 'mkdir -p "${!#}/member"; exit 1'
      put YmVmb3Jl
      refused "copying etcd-data to etcd-copy failed" env PATH="$T/half:$PATH" "$etcd" copy
      [ ! -e "$RUN/etcd-copy" ] || fail "a copy that failed half way looks whole"
      "$etcd" start
      "$etcd" copy
      # What the failed copy left behind must not be part of this one.
      rev=$(revision)
      put b2xk
      "$etcd" put-back old
      has YmVmb3Jl || fail "the copy after a failed one does not hold what was written before it"
      ! has b2xk || fail "the copy after a failed one holds what was written after it"
      [ "$(revision)" = "$rev" ] || fail "put-back old is at another revision than the copy"
      put bmV3
      refused "copying etcd-data to etcd-copy failed" env PATH="$T/half:$PATH" "$etcd" put-back now
      "$etcd" start
      has bmV3 || fail "a put-back that failed changed etcd's data"
      # With its data gone, etcd would start as a new and empty store.
      "$etcd" stop
      mv "$RUN/etcd-data" "$RUN/away"
      refused "etcd-data is gone" "$etcd" start
      mv "$RUN/away" "$RUN/etcd-data"
      "$etcd" start ;;
    stopped)
      "$etcd" stop
      refused "reading key b2xk failed" absent b2xk ;;
    killed)
      old=$(server)
      kill -9 "$old"
      while kill -0 "$old" 2>/dev/null; do sleep 0.1; done
      refused "etcd ended before the run did" "$etcd" copy
      refused "etcd ended before the run did" "$etcd" start ;;
    stale) # etcd is gone, and its number in etcd.pid now belongs to another process
      old=$(server)
      kill -9 "$old"
      while kill -0 "$old" 2>/dev/null; do sleep 0.1; done
      # stand_in CLIENT_PORT PEER_PORT: a "sleep" that looks like the etcd on these ports. $other is it.
      stand_in() {
        local line="/x/etcd --data-dir=etcd-data --listen-client-urls=http://127.0.0.1:$1 --x"
        line+=" --listen-peer-urls=http://127.0.0.1:$2 --y"
        set -m # as etcd, the head of its own process group
        bash -c "exec -a '$line' sleep 300" >/dev/null 2>&1 &
        other=$!
        set +m
        disown "$other"
        until [[ $(ps -ww -p "$other" -o command=) == "$line "* ]]; do
          kill -0 "$other" 2>/dev/null || fail "a stand-in for etcd did not start"
          sleep 0.1
        done
        echo "$other" >"$RUN/etcd.pid"
      }
      # With both ports right it passes for this run's etcd, so below only the port can tell.
      stand_in "$ETCD_PORT" "$ETCD_PEER_PORT"
      "$etcd" stop
      ! kill -0 "$other" 2>/dev/null || fail "stop did not end a stand-in on both ports of the run"
      for both in "$ETCD_PORT 1" "1 $ETCD_PEER_PORT" "1 2"; do
        read -r client peer <<<"$both"
        stand_in "$client" "$peer"
        for verb in copy stop; do
          refused "etcd ended before the run did" "$etcd" "$verb"
          kill -0 "$other" 2>/dev/null || fail "$verb killed a process that is not this run's etcd ($both)"
        done
        kill "$other"
      done ;;
    silent-ps) # a "ps" that a signal ended says nothing: see command_of in lab/env.sh
      echo 2 >"$T/ps-silent"
      PATH="$T/ps:$PATH" "$etcd" copy
      [ "$(cat "$T/ps-silent")" = 0 ] || fail "etcd.sh did not ask ps three times"
      # One that never says anything must not hold up the run, and etcd must not be called dead.
      old=$(server)
      echo 1000 >"$T/ps-silent"
      # shellcheck disable=SC2329 # etcd.sh calls it, and its clock moves on
      sleep() { command sleep "$@"; SECONDS=$((SECONDS + 10)); }
      export -f sleep
      refused "no answer from ps about process $old" env PATH="$T/ps:$PATH" "$etcd" stop
      unchanged "$old" ;;
    frozen) # a stopped process cannot act on SIGTERM. "sleep" moves the clock of etcd.sh on.
      # Not after SIGKILL: a busy machine may take a while to end the process, and must get the time.
      # shellcheck disable=SC2329 # etcd.sh calls them
      kill() { [ "$1" != -9 ] || sigkilled=1; builtin kill "$@"; }
      # shellcheck disable=SC2329
      sleep() { command sleep "$@"; [ -n "${sigkilled:-}" ] || SECONDS=$((SECONDS + 5)); }
      export -f kill sleep
      kill -STOP "$(server)"
      refused "did not stop on SIGTERM" "$etcd" stop
      [ ! -e "$RUN/etcd.pid" ] || fail "etcd.pid is left although etcd is gone" ;;
    taken) # another etcd takes the port while ours is down, and answers there
      stub squat "\"$BIN/etcd\" --data-dir='$T/squatter' --listen-client-urls=http://127.0.0.1:$ETCD_PORT \\
  --advertise-client-urls=http://127.0.0.1:$ETCD_PORT --listen-peer-urls=http://127.0.0.1:$((PORT_BASE + 4)) \\
  >'$T/squatter.log' 2>&1 &
until curl -fsS --max-time 5 http://127.0.0.1:$ETCD_PORT/health >/dev/null 2>&1; do
  { kill -0 \$! 2>/dev/null && [ \$SECONDS -lt 60 ]; } || { cat '$T/squatter.log' >&2; exit 1; }
  sleep 0.2
done
exec \"\$REAL_CP\" \"\$@\""
      refused "etcd did not become ready" env PATH="$T/squat:$PATH" "$etcd" copy ;;
    signal-self) # to etcd.sh, between its stop and its start
      # shellcheck disable=SC2016 # the stand-in expands it, not this script
      stub self 'kill -TERM $PPID; exec "$REAL_CP" "$@"'
      refused "not starting etcd" env PATH="$T/self:$PATH" "$etcd" copy ;;
    signal-run) # to the whole run, between stop and start
      stub run "trap '' TERM; kill -TERM $PPID; while [ ! -e '$RUN/stopping' ]; do sleep 0.1; done
exec \"\$REAL_CP\" \"\$@\""
      PATH="$T/run:$PATH" "$etcd" copy ;;
    signal-start) # to etcd.sh, while its new etcd is starting
      # The first "curl" that asks whether it is ready signals and fails. Later ones succeed, so a
      # start that went on waiting would end well.
      mkdir "$T/early"
      # shellcheck disable=SC2016 # the stand-in expands it, not this script
      printf '#!/bin/sh\n[ -e "%s" ] && exit 0\n: >"%s"\nkill -TERM $PPID\nexit 1\n' \
        "$T/signalled" "$T/signalled" >"$T/early/curl"
      chmod +x "$T/early/curl"
      refused "stopped etcd before it was ready" env PATH="$T/early:$PATH" "$etcd" copy
      [ ! -e "$RUN/etcd.pid" ] || fail "an interrupted start left its etcd running" ;;
    late) # a call by hand, outside the command's process group, that outlives the command
      stub late "trap '' TERM HUP; : >'$T/in-late'; while [ ! -e '$RUN/stopping' ]; do sleep 0.1; done
sleep 3; exec \"\$REAL_CP\" \"\$@\""
      set -m
      PATH="$T/late:$PATH" "$etcd" copy >"$T/late.log" 2>&1 &
      echo $! >"$T/late.pid"
      set +m
      while [ ! -e "$T/in-late" ]; do sleep 0.1; done ;;
    *) fail "unknown case $1" ;;
  esac
  echo "case $1 reached its end"
  exit 0
fi

# etcd_case CASE STATUS [TEXT]: the run of this case ends with STATUS, says TEXT and leaves nothing.
etcd_case() {
  local status=0
  RUN_NAME=test-etcd PORT_BASE=$ports "$ROOT/lab/run.sh" etcd "$ROOT/lab/test-etcd.sh" "$1" >"$T/out" 2>&1 || status=$?
  [ "$status" -eq "$2" ] || { cat "$T/out" >&2; fail "etcd case $1: the run exits $status, want $2"; }
  # A run that must fail would also "pass" if a check inside it had failed. Only "signal-run" is cut off.
  [ "$1" = signal-run ] || said "case $1 reached its end"
  [ -z "${3:-}" ] || said "$3"
  free "$ports"
}
# no_restart CASE: etcd was started once, at the start of the run, and never again.
no_restart() { [ ! -e "$LAB/test-etcd/etcd-2.log" ] || fail "etcd case $1: etcd was started again"; }

etcd_case copies 0
etcd_case refusals 0
etcd_case half-copy 0
etcd_case silent-ps 0
etcd_case stopped 1 "etcd was stopped and not started again"
etcd_case killed 1 "etcd ended before the run did"
no_restart killed
etcd_case stale 1 "etcd ended before the run did"
no_restart stale
etcd_case frozen 1 "etcd was stopped and not started again"
etcd_case taken 1 "etcd was stopped and not started again"
rm -rf "${T:?}/squatter" # it was in the command's process group, which the run has stopped
etcd_case signal-self 1 "etcd was stopped and not started again"
no_restart signal-self
etcd_case signal-start 1 "etcd was stopped and not started again"
etcd_case signal-run 143
no_restart signal-run
etcd_case late 1 "etcd was stopped and not started again"
! grep -q "is under way" "$T/out" || fail "cleanup did not wait for a call of lab/etcd.sh that was under way"
! kill -0 "$(cat "$T/late.pid")" 2>/dev/null || fail "the run ended while a call of lab/etcd.sh was still going on"
no_restart late
rm -rf "$LAB/test-etcd"
