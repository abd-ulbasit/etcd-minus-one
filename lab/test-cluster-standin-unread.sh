# shellcheck shell=bash
# The part of lab/test-cluster.sh that runs the clean-up of up.sh, down.sh and lab/run.sh while nobody
# can read their messages. Sourced by it, after test-cluster-standin-down.sh, which has broken.
#
# It exists because a terminal that is closed, or a "| head", once ended a clean-up at its first
# message. If it were wrong, a cluster or a server could be left behind, and a dead minus go unsaid.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

# unread WAY COMMAND...: run it with stdout and stderr into a pipe whose reader leaves. "pipe": a write
# then kills with SIGPIPE. "error": SIGPIPE is ignored and the write fails, as on a closed terminal.
# perl sets either: some that run tests ignore SIGPIPE, and a shell cannot take that back. It leaves
# the exit status in "got".
# The reader leaves before COMMAND starts. With LEAVES="$T/leave" a stand-in calls that, later: while
# nobody reads, a script that starts a program in a group of its own can lose it, because bash 3.2
# sometimes says "child setpgid" there, and in the way "pipe" that kills the program.
unread() {
  local how=DEFAULT
  [ "$1" = pipe ] || how=IGNORE
  shift
  rm -f "$T/nobody" "$T/left" && mkfifo "$T/nobody"
  # Not our child, so that it is gone, and not a zombie, as soon as it is killed.
  (/bin/cat "$T/nobody" >/dev/null 2>&1 &
    echo $! >"$T/reader")
  # shellcheck disable=SC2016 # the stand-in expands it
  printf '#!/bin/sh\nread -r pid <"%s"\nkill "$pid"\nwhile kill -0 "$pid" 2>/dev/null; do /bin/sleep 0.05; done\n: >"%s"\n' \
    "$T/reader" "$T/left" >"$T/leave" && chmod +x "$T/leave"
  got=0
  # shellcheck disable=SC2016 # that is perl
  (exec 9>"$T/nobody"
    [ -n "${LEAVES:-}" ] || "$T/leave"
    exec /usr/bin/perl -e '$SIG{PIPE} = shift; exec @ARGV or die' "$how" "$@" >&9 2>&9) || got=$?
  [ -e "$T/left" ] || bad "the reader never left: $*"
}

unread_down() { # minus had died: down.sh says so before it removes the cluster
  local way
  for way in pipe error; do
    made_up u
    echo inactive >"$CL/state-u"
    unread "$way" "$TREE/lab/cluster/down.sh" u
    gone u
    [ "$got" -eq 1 ] || bad "down.sh, unread ($way): exit $got, want 1 for a minus that died"
  done
}
unread_good_down() { # minus ended well, and only the last line is not read
  local way
  for way in pipe error; do
    made_up v
    unread "$way" "$TREE/lab/cluster/down.sh" v
    gone v
    [ "$got" -eq 0 ] || bad "down.sh, unread ($way): exit $got, want 0 for a good run"
  done
}
# unread_docker: a docker that warns at each call. Its client is a Go program, which dies of SIGPIPE at a
# message on stderr that nobody reads, also where SIGPIPE was ignored.
unread_docker() {
  local way
  mkdir -p "$T/warns"
  # shellcheck disable=SC2016 # that is perl
  printf '#!/bin/bash\n%s || exit 141\nexec "%s" "$@"\n' \
    "/usr/bin/perl -e '\$SIG{PIPE} = q(DEFAULT); \$| = 1; print STDERR qq(WARNING\\n)'" "$(command -v docker)" >"$T/warns/docker"
  chmod +x "$T/warns/docker"
  for way in pipe error; do
    made_up v
    PATH=$T/warns:$PATH REMOVE_SECONDS=5 unread "$way" "$TREE/lab/cluster/down.sh" v
    gone v
  done
}
unread_up() { # up.sh fails after kind made the cluster, and says why before it cleans up
  local way
  to_etcd minus kube-apiserver
  # shellcheck disable=SC2016 # the stand-in expands it
  echo '[ -z "${LEAVES:-}" ] || "$LEAVES"' >>"$CL/kind"
  # With a reader, so that fetch.sh, which prints, has downloaded kind before nobody reads.
  refused_cluster "connections to etcd are not of minus" w
  for way in pipe error; do
    : >"$CL/calls"
    # Without the echo in cleanup, remove_ours would look for the words of a message for all this time.
    LEAVES=$T/leave unread "$way" env RUN_ID=q REMOVE_SECONDS=20 "$TREE/lab/cluster/up.sh" w
    gone w
    grep -q "^rm -f -v em1-w" "$CL/calls" || bad "up.sh, unread ($way): no cluster was made and removed"
    [ "$got" -ne 0 ] || bad "up.sh, unread ($way): it passed"
  done
}
unread_good_up() { # only the last line, "up: ...", is not read: up.sh fails, so its cluster must go
  local way
  exits 0 "^up: cluster em1-x" up_q x # with a reader, for the download of kind
  for way in pipe error; do
    LEAVES=$T/leave unread "$way" env RUN_ID=q "$TREE/lab/cluster/up.sh" w
    [ "$got" -ne 0 ] || bad "up.sh, last line unread ($way): it passed"
    gone w
  done
}

# stands_for_run: lab/run.sh with a stand-in for etcd.sh. Its "stop" kills and then says so and fails, as
# the real one. apiserver.sh is the real one: it warns before it kills.
# shellcheck disable=SC2016 # the stand-in expands what stands in single quotes
stands_for_run() {
  printf '%s\n' '#!/usr/bin/env bash' 'set -e' 'run=$(dirname "$0")/../.lab/unread' \
    'if [ "$1" = start ]; then : >"$CL/etcd"; : >"$run/etcd.pid"; [ ! -e "$CL/apiserver.pid" ] || cp "$CL/apiserver.pid" "$run/"' \
    'else rm -f "$CL/etcd"; [ -e "$CL/etcd-ok" ] || { echo "was killed" >&2; exit 1; }; fi' >"$TREE/lab/etcd.sh"
  echo '#!/bin/sh' >"$TREE/lab/fetch.sh"
  # shellcheck disable=SC2016 # the stand-in expands it
  echo '#!/bin/sh
[ -z "${LEAVES:-}" ] || "$LEAVES"
exit 1' >"$T/dies"
  # It is ready, and then does not go at SIGTERM.
  echo '#!/bin/sh
trap "" TERM
echo "listening on 127.0.0.1:1"
exec /bin/sleep 60' >"$T/stays"
  # It is ready, ends well at SIGTERM and says which process it is.
  # shellcheck disable=SC2016 # the stand-in expands it
  printf '%s\n' '#!/bin/bash' 'echo $$ >"$CL/minus.pid"' 'trap "exit 0" TERM' 'echo "listening on 127.0.0.1:1"' \
    'while :; do /bin/sleep 0.1; done' >"$T/good"
  chmod +x "$T/dies" "$T/stays" "$T/good"
}
# deaf_server: a process that looks like the kube-apiserver of the run and ignores SIGTERM: "server".
deaf_server() {
  rm -f "$CL/deaf"
  bash -c "exec -a '/x/kube-apiserver --etcd-servers=http://127.0.0.1:23901 --x --secure-port=23903' \
    bash -c 'trap \"\" TERM; : >\"$CL/deaf\"; while :; do /bin/sleep 0.1; done'" >/dev/null 2>&1 &
  server=$!
  disown "$server" # or the shell prints a note when it is killed
  until [ -e "$CL/deaf" ]; do
    kill -0 "$server" 2>/dev/null || bad "a stand-in for kube-apiserver did not start"
    /bin/sleep 0.05
  done
  echo "$server" >"$CL/apiserver.pid"
}
run_unread() { # WAY MINUS: a run whose messages nobody reads leaves no server and no lock
  local server
  deaf_server
  # No wait, so that stop_group gives up at once, and apiserver.sh, which looks at the clock, soon.
  # shellcheck disable=SC2329 # the scripts call it
  (sleep() { [[ $0 != */apiserver.sh ]] || SECONDS=$((SECONDS + 5)); }
    export -f sleep
    LEAVES=$T/leave unread "$1" env RUN_NAME=unread PORT_BASE=23900 MINUS_BIN="$T/$2" "$TREE/lab/run.sh" etcd "$T/leave"
    [ "$got" -ne 0 ] || bad "lab/run.sh, unread ($1, minus that $2): it passed") || exit 1
  # It may have got SIGKILL just now.
  for _ in $(seq 100); do kill -0 "$server" 2>/dev/null || break; /bin/sleep 0.05; done
  ! kill -9 "$server" 2>/dev/null || bad "lab/run.sh, unread ($1, minus that $2): kube-apiserver is left"
  [ ! -e "$CL/etcd" ] || bad "lab/run.sh, unread ($1, minus that $2): etcd is left"
  [ ! -e "$TREE/.lab/unread.lock" ] || bad "lab/run.sh, unread ($1, minus that $2): the lock is left"
}
# status_is STATUS COMMAND...: a run of COMMAND with a good minus, unread in both ways, ends with STATUS.
status_is() {
  local way want=$1
  shift
  for way in pipe error; do
    # shellcheck disable=SC2016 # that sh expands them
    LEAVES=$T/leave unread "$way" env RUN_NAME=unread PORT_BASE=23900 MINUS_BIN="$T/good" "$TREE/lab/run.sh" \
      etcd sh -c '"$0" && "$@"' "$T/leave" "$@"
    [ "$got" -eq "$want" ] || bad "lab/run.sh, unread ($way), $*: exit $got, want $want"
    [ ! -e "$CL/etcd" ] && [ ! -e "$TREE/.lab/unread.lock" ] || bad "lab/run.sh, unread ($way), $*: etcd or the lock is left"
  done
}
# The status tells what the messages that nobody read would have told.
unread_status() {
  local other
  stands_for_run
  status_is 1 true # the stop of etcd fails
  : >"$CL/etcd-ok"
  status_is 7 sh -c 'exit 7'
  status_is 1 sh -c "echo other >'$TREE/.lab/unread/ports.txt'" # the stop of the API server fails
  /bin/sleep 60 >/dev/null 2>&1 &
  other=$!
  disown "$other"
  echo "$other" >"$CL/apiserver.pid" # a process that is not the server: said and left alone
  status_is 0 true
  kill "$other"
  while kill -0 "$other" 2>/dev/null; do /bin/sleep 0.05; done
  status_is 1 true # now it is a server that died
  rm "$CL/apiserver.pid"
  status_is 1 rm "$TREE/.lab/unread/etcd.pid" # etcd was stopped and not started again
}
# A run folder that is gone does not end the clean-up: minus is stopped and the lock freed.
gone_folder() {
  stands_for_run
  exits 1 "etcd was stopped" env RUN_NAME=unread PORT_BASE=23900 MINUS_BIN="$T/good" "$TREE/lab/run.sh" \
    etcd rm -rf "$TREE/.lab/unread"
  ! kill -9 "$(cat "$CL/minus.pid")" 2>/dev/null || bad "lab/run.sh, run folder gone: minus is left"
  [ ! -e "$TREE/.lab/unread.lock" ] || bad "lab/run.sh, run folder gone: the lock is left"
}
unread_run() {
  local way
  stands_for_run
  for way in pipe error; do
    run_unread "$way" dies
    run_unread "$way" stays
  done
}
# What could not be written must not come out in a later $(...), where remove_ours, for one, would
# take its words for containers.
# shellcheck disable=SC2016 # that shell expands them
unread_say() {
  unread error bash -c 'set -euo pipefail; source "$1"; say lost; got=$(true); [ -z "$got" ]' _ "$TREE/lab/env.sh"
  [ "$got" -eq 0 ] || bad "say: what could not be written is in the next \$(...)"
}
# with_run CHECK: run_unread needs the stand-ins of lab/run.sh, which "world" takes away.
with_run() { stands_for_run && "$@"; }
# shellcheck disable=SC2016 # lines of the scripts
unread_group() {
  unread_say
  unread_down
  unread_good_down
  unread_docker
  world
  unread_good_up
  world
  unread_up
  world
  unread_run
  world
  unread_status
  world
  gone_folder
  # Each part, taken out.
  broken cluster/down.sh '/^trap .. PIPE  /d' "the cluster or the lock" unread_down
  broken cluster/down.sh 's/  say "down.sh: $why"/  echo "down.sh: $why" >\&2/' "the cluster or the lock" unread_down
  broken cluster/up.sh '/^  trap .. PIPE; echo/d' "the cluster or the lock" unread_up
  broken cluster/up.sh 's/  say "up.sh: no cluster \(.*\)"$/  echo "up.sh: no cluster \1" >\&2/' "the cluster or the lock" unread_up
  broken run.sh '/^  trap .. PIPE; echo/d' "is left" with_run run_unread pipe dies
  broken apiserver.sh 's/  say "kube-apiserver did not \(.*\)"$/  echo "kube-apiserver did not \1" >\&2/' "kube-apiserver is left" with_run run_unread error dies
  broken cluster/up.sh '/^up=1$/d; s/^echo "up: cluster/up=1; &/' "the cluster or the lock" unread_good_up
  broken cluster/down.sh 's/ || true # the status.*//' "exit 1, want 0" unread_good_down
  broken cluster/common.sh 's/(containers 2>.dev.null)/(containers)/' "the cluster or the lock" unread_docker
  broken cluster/common.sh 's/ 2>&1) || say "$words"/ >\&2) || :/' "the cluster or the lock" unread_docker
  broken apiserver.sh 's/  say "process $pid is not \(.*\)"$/  echo "process $pid is not \1" >\&2/' "exit 1, want 0" unread_status
  broken run.sh 's/|| say "failed: logs are in .lab\/$RUN_NAME"/|| echo "failed" >\&2/' "exit 1, want 7" unread_status
  broken run.sh 's/etcd.sh" stop || \[ .*$/etcd.sh" stop || true/' "exit 0, want 1" unread_status
  broken run.sh 's/apiserver.sh" stop || status=1$/apiserver.sh" stop || true/' "exit 0, want 1" unread_status
  broken run.sh 's/say "kube-apiserver ended\(.*\)"$/echo "kube-apiserver ended\1" >\&2/' "etcd or the lock is left" unread_status
  broken run.sh 's/say "etcd was stopped\(.*\)"$/echo "etcd was stopped\1" >\&2/' "etcd or the lock is left" unread_status
  broken run.sh 's/^  : >"$RUN\/stopping" || true/  : >"$RUN\/stopping"/' "lock is left|minus is left|does not say" gone_folder
  # bash 3.2 alone keeps what it could not write.
  unread error bash -c 'echo lost 2>/dev/null; got=$(true); [ -z "$got" ] || : >"$1"' _ "$T/kept"
  [ -e "$T/kept" ] || return 0
  broken env.sh 's/ || echo >.dev.null; }$/ || true; }/' "is in the next" unread_say
  broken cluster/up.sh 's/^  trap .. PIPE; echo .*/  trap "" PIPE/' "the cluster or the lock" unread_up
}
