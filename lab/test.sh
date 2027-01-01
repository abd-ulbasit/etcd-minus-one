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
  interval_is() {
    [[ $(ps -ww -p "$(server)" -o command=) == *"--etcd-compaction-interval=$1 "* ]] ||
      fail "the kube-apiserver does not run with a compaction interval of $1"
  }
  # The run must be on the ports of its PORT_BASE, or the outer test looks for leftovers in the wrong place.
  listens() { # PORT...
    for port in "$@"; do port_in_use "$port" || fail "nothing listens on port $port of PORT_BASE $PORT_BASE"; done
  }
  run_line_is() { # PART: the first line of the message log names this run and this part
    [[ $(head -n 1 "$RUN/minus.jsonl") == *'"run":"'"$RUN_ID"'","part":"'"$1"'"'* ]] ||
      fail "the run line of minus.jsonl does not say run $RUN_ID, part $1"
  }
  case $1 in
    api)
      listens "$PORT_BASE" $((PORT_BASE + 1)) $((PORT_BASE + 2)) $((PORT_BASE + 3))
      run_line_is B
      [[ $(head -n 1 "$RUN/minus.jsonl") == *DELETE:/registry/configmaps/default/ghost* ]] ||
        fail "the run line of minus.jsonl does not have the flag"
      [ "$(cat "$RUN/compaction.txt")" = 5m ] || fail "compaction.txt does not say 5m"
      interval_is 5m
      # TZ is 12 hours behind UTC here, so a log in local time would start before the run did.
      at=$(grep -m1 -E '^[IWEF][0-9]{4} ' "$RUN/apiserver-1.log" | cut -c2-14)
      [[ ! $at < $SINCE ]] || fail "apiserver-1.log starts at $at, before $SINCE: it is not in UTC"

      # Without the run's PORT_BASE, stop and restart would not know the server: both must be refused.
      old=$(server)
      for verb in stop restart; do
        ! env -u PORT_BASE "$api" "$verb" >"$T/verb.log" 2>&1 || fail "$verb without the run's PORT_BASE passed"
        grep -q "same PORT_BASE" "$T/verb.log" || { cat "$T/verb.log" >&2; fail "$verb was refused for another reason"; }
        { [ "$(server)" = "$old" ] && kill -0 "$old"; } || fail "$verb without the run's PORT_BASE touched the run"
      done

      # A restart reads the interval of the first start, whatever COMPACTION says by then.
      echo 7m >"$RUN/compaction.txt"
      COMPACTION=9m "$api" restart || fail "restart left the old kube-apiserver running"
      [ -s "$RUN/apiserver-2.log" ] || fail "restart wrote no apiserver-2.log"
      interval_is 7m

      # A second restart while one is under way must be refused and leave the first alone.
      old=$(server)
      "$api" restart & first=$!
      while [ "$(server)" = "$old" ] && kill -0 "$first" 2>/dev/null; do sleep 0.05; done
      kill -STOP "$first"
      second=0
      "$api" restart >"$T/verb.log" 2>&1 || second=$?
      kill -CONT "$first"
      wait "$first" || fail "the first of two restarts failed"
      [ "$second" -ne 0 ] || fail "a second restart ran while the first was under way"
      grep -q "is under way" "$T/verb.log" || { cat "$T/verb.log" >&2; fail "the second restart failed for another reason"; }
      "$BIN/kubectl" get --raw /readyz >/dev/null || fail "no kube-apiserver answers after two restarts"
      kill -0 "$(server)" || fail "apiserver.pid is gone or stale after two restarts"

      # A restart that outlives the command, as one typed by hand may: cleanup must still stop all. It
      # is frozen with the lock held until well after cleanup began, which has to wait for it. Its
      # parent stays, because the system wakes a stopped process group that nothing looks after.
      old=$(server)
      set -m
      (set -m
        "$api" restart >"$T/late.log" 2>&1 &
        late=$!
        echo "$late" >"$T/late.pid"
        while [ "$(server)" = "$old" ] && kill -0 "$late" 2>/dev/null; do sleep 0.05; done
        kill -STOP "$late"
        : >"$T/frozen"
        while [ ! -e "$RUN/stopping" ]; do sleep 0.1; done
        sleep 10
        kill -CONT "$late"
        wait) >"$T/parent.log" 2>&1 &
      set +m
      while [ ! -e "$T/frozen" ]; do sleep 0.05; done ;;
    kill-minus) pkill -9 -f "minus -listen 127.0.0.1:$MINUS_PORT " && sleep 1 ;;
    kill-etcd) pkill -9 -f "etcd --data-dir=etcd-data --listen-client-urls=http://127.0.0.1:$ETCD_PORT " && sleep 1 ;;
    kill-apiserver) kill -9 "$(server)" && sleep 1 ;;
    fail-minus-at-stop)
      # A stopped minus cannot act on SIGTERM. It is killed once cleanup has begun, so that it is
      # still there when cleanup looks, and then ends badly, as when it cannot write its end line.
      pid=$(pgrep -f "minus -listen 127.0.0.1:$MINUS_PORT ")
      kill -STOP "$pid"
      set -m
      (while [ ! -e "$RUN/stopping" ]; do sleep 0.1; done; sleep 2; kill -9 "$pid") >/dev/null 2>&1 & ;;
    hold) # stay inside the run until the outer test has seen enough
      listens "$PORT_BASE" $((PORT_BASE + 1)) $((PORT_BASE + 2))
      run_line_is A
      # A file, not the folder that mkdir made: test-lock.sh checks take_lock, and this that run.sh uses it.
      [ -f "$LAB/$RUN_NAME.lock" ] || fail "the run does not hold a lock made by take_lock"
      # A run that is refused for its ports, which are ours, must give its own lock back.
      ! RUN_NAME=$RUN_NAME-late "$ROOT/lab/run.sh" etcd true >"$T/late.$$" 2>&1 || fail "a run on taken ports passed"
      grep -q "is already in use" "$T/late.$$" || fail "a run on taken ports was refused for another reason"
      [ ! -e "$LAB/$RUN_NAME-late.lock" ] || fail "a run that was refused for its ports left its lock"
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
trap ': >"$T/release"; [ ! -f "$T/squatter.pid" ] || kill "$(cat "$T/squatter.pid")" 2>/dev/null; rm -rf "$T"' EXIT

# A "ps" that says nothing for as many calls as $T/ps-silent has, as if a signal had ended it.
mkdir "$T/ps"
cat >"$T/ps/ps" <<EOF
#!/usr/bin/env bash
left=\$(cat "$T/ps-silent")
[ "\$left" -gt 0 ] || exec "$(command -v ps)" "\$@"
echo \$((left - 1)) >"$T/ps-silent"
exit 143
EOF
chmod +x "$T/ps/ps"

free() { # PORT_BASE: nothing may be left on its four ports
  for port in "$1" $(($1 + 1)) $(($1 + 2)) $(($1 + 3)); do
    ! port_in_use "$port" || fail "a server is left on port $port"
  done
}
free "$ports"
free $((ports + 4))

# shellcheck source=lab/test-lock.sh
source "$ROOT/lab/test-lock.sh" # take_lock of lab/env.sh

# said TEXT: what ran last failed for this reason, and not for some other one.
said() { grep -qE -- "$1" "$T/out" || { cat "$T/out" >&2; fail "the output does not say: $1"; }; }

# The exit status of the command is that of the run. All checks inside a run rely on this.
status=0
RUN_NAME=test-exit PORT_BASE=$ports "$ROOT/lab/run.sh" etcd sh -c 'exit 7' >"$T/out" 2>&1 || status=$?
[ "$status" -eq 7 ] || { cat "$T/out" >&2; fail "a command that exits 7: the run exits $status"; }
free "$ports"

# refused STATUS SETTING [TEXT]: run.sh must refuse with this status, say why (by default the name of
# the setting) and start nothing.
refused() {
  local status=0
  env RUN_NAME=test-refused PORT_BASE="$ports" "$2" "$ROOT/lab/run.sh" etcd true >"$T/out" 2>&1 || status=$?
  [ "$status" -eq "$1" ] || { cat "$T/out" >&2; fail "$2: exit $status, want $1"; }
  said "${3:-${2%%=*}}"
}
refused 2 RUN_NAME=../out
refused 2 RUN_NAME=run.lock
refused 2 PORT_BASE=08
refused 2 "RUN_ID=a b"
refused 2 MINUS_FLAGS=
refused 2 MINUS_FLAGS=-listen=127.0.0.1:1
refused 2 "MINUS_FLAGS=-skip-change='x'"
mkdir -p "$LAB" && : >"$LAB/test-refused.lock" # as taken by a run that has not yet written anything
refused 1 RUN_NAME=test-refused "another run is using"
rm "$LAB/test-refused.lock"

# shellcheck source=lab/test-stop.sh
source "$ROOT/lab/test-stop.sh" # lab/apiserver.sh stop

# shellcheck source=lab/test-collect.sh
source "$ROOT/lab/test-collect.sh" # lab/collect.sh
# shellcheck source=lab/test-rows.sh
source "$ROOT/lab/test-rows.sh" # lab/rows.sh and make rows, with stand-ins
# shellcheck source=lab/test-rows-servers.sh
source "$ROOT/lab/test-rows-servers.sh" # lab/rows.sh, with real servers

# shellcheck source=lab/test-etcd.sh
source "$ROOT/lab/test-etcd.sh" # lab/etcd.sh

# A whole run with a flag, restarts and all.
SINCE=$(date -u +'%m%d %H:%M:%S')
export SINCE
RUN_NAME=test-api PORT_BASE=$ports RUN_ID=test-$$ TZ=Etc/GMT+12 \
  MINUS_FLAGS="-late=1s -skip-change=DELETE:/registry/configmaps/default/ghost" \
  "$ROOT/lab/run.sh" all "$self" api || fail "the run with a flag and restarts failed"
[[ $(tail -n 1 "$LAB/test-api/minus.jsonl") == *'"end"'* ]] || fail "minus.jsonl has no end line"
! kill -0 "$(cat "$T/late.pid")" 2>/dev/null || fail "the run ended while a restart of it was still going on"
[ ! -e "$LAB/test-api/apiserver.pid" ] || fail "apiserver.pid is left after the run"
# Also the logs of the restarts: verdict refuses a log of the API server without this first line.
for log in 1 2 3; do
  [ "$(head -n 1 "$LAB/test-api/apiserver-$log.log")" = "run test-$$" ] ||
    fail "apiserver-$log.log does not begin with \"run test-$$\""
done
free "$ports"

# An API server that never becomes ready, here because of its interval, must fail the run.
if RUN_NAME=test-dies PORT_BASE=$ports COMPACTION=never "$ROOT/lab/run.sh" all true >"$T/out" 2>&1; then
  fail "the run passed although its kube-apiserver never became ready"
fi
said 'invalid argument "never"'
said "kube-apiserver did not become ready"
free "$ports"

# dies MODE PART TEXT: a run whose servers did not last, or whose minus ended badly, must fail.
dies() {
  if RUN_NAME=test-dies PORT_BASE=$ports RUN_ID=test "$ROOT/lab/run.sh" "$1" "$self" "$2" >"$T/out" 2>&1; then
    fail "$2: the run passed"
  fi
  said "$3"
  free "$ports"
}
dies etcd kill-minus "minus ended before the run did"
dies etcd kill-etcd "etcd ended before the run did"
dies etcd fail-minus-at-stop "minus ended with status"
dies all kill-apiserver "kube-apiserver ended before the run did"

# A run started at the same moment can take a port after run.sh looked at it. Ours then fails to bind,
# and the other one answers there. To make that happen every time, the go that run.sh builds with first
# starts an etcd on the port.
mkdir "$T/bin"
cat >"$T/bin/go" <<'EOF'
#!/usr/bin/env bash
"$SQUATTER" --data-dir="$T/squatter" --listen-client-urls="http://127.0.0.1:$TAKE" \
  --advertise-client-urls="http://127.0.0.1:$TAKE" --listen-peer-urls="http://127.0.0.1:$PEER" >"$T/squatter.log" 2>&1 &
echo $! >"$T/squatter.pid"
# Without it the port is free, and the run would rightly pass.
until curl -fsS --max-time 5 "http://127.0.0.1:$TAKE/health" >/dev/null 2>&1; do
  { kill -0 $! 2>/dev/null && [ "$SECONDS" -lt 60 ]; } ||
    { cat "$T/squatter.log" >&2; echo "the etcd that takes port $TAKE did not start" >&2; exit 1; }
  sleep 0.2
done
exec "$REAL_GO" "$@"
EOF
chmod +x "$T/bin/go"
taken() { # PORT NAME: the server NAME, whose port is taken, must not count as ready
  local squatter
  if env SQUATTER="$BIN/etcd" TAKE="$1" PEER=$((ports + 4)) REAL_GO="$(command -v go)" PATH="$T/bin:$PATH" \
    RUN_NAME=test-taken PORT_BASE="$ports" "$ROOT/lab/run.sh" etcd true >"$T/out" 2>&1; then
    fail "the run passed although port $1 was taken"
  fi
  squatter=$(cat "$T/squatter.pid")
  kill "$squatter" || { cat "$T/out" >&2; fail "the etcd that takes port $1 did not last"; }
  # Until it is gone, not until the port is free: it gives its other port back later, and the next one
  # needs that too. Most likely it once did not get it, in this run:
  # https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/53144459543
  while kill -0 "$squatter" 2>/dev/null; do sleep 0.1; done
  rm -rf "$T/squatter" "$T/squatter.pid"
  said "$2 did not become ready"
  free "$ports"
}
taken "$ports" etcd
taken $((ports + 1)) minus

# A request to etcd that gets no answer must not hold up the run, as it once did for 17 minutes: see
# ready in etcd.sh.
# For the first request etcd is frozen: the system takes the connection and nothing answers, so curl
# must give up by itself (status 28). Without a short limit it is not even sent: it might never end.
cat >"$T/bin/curl" <<'EOF'
#!/usr/bin/env bash
[ ! -e "$T/froze" ] || exec "$REAL_CURL" "$@"
: >"$T/froze"
[[ " $* " =~ " --max-time "([0-9]+)" " ]] && [ "${BASH_REMATCH[1]}" -le 10 ] || exit 1
pid=$(pgrep -f "etcd --data-dir=etcd-data --listen-client-urls=http://127.0.0.1:$ASKED ")
kill -STOP "$pid"
status=0
"$REAL_CURL" "$@" || status=$?
kill -CONT "$pid"
[ "$status" -ne 28 ] || : >"$T/gave-up"
exit "$status"
EOF
chmod +x "$T/bin/curl"
rm "$T/bin/go" # the squatter is done with
env REAL_CURL="$(command -v curl)" ASKED="$ports" PATH="$T/bin:$PATH" RUN_NAME=test-exit PORT_BASE="$ports" \
  "$ROOT/lab/run.sh" etcd true >"$T/out" 2>&1 || { cat "$T/out" >&2; fail "the run failed after a request without an answer"; }
[ -e "$T/froze" ] || fail "etcd.sh did not ask etcd with curl"
[ -e "$T/gave-up" ] || fail "etcd.sh waits without a limit for an answer of etcd"
free "$ports"

# A server that never answers is given up after a time, not after a number of tries, each of which
# may take 5 seconds. So that the test does not wait, "sleep" also moves the clock of etcd.sh on.
printf '#!/bin/sh\nexit 1\n' >"$T/bin/curl"
hurried_run() (
  # shellcheck disable=SC2329 # etcd.sh calls it
  sleep() {
    command sleep "$@"
    [ "$1" != 0.2 ] || { echo >>"$T/tries"; SECONDS=$((SECONDS + 10)); }
  }
  export -f sleep
  PATH="$T/bin:$PATH" RUN_NAME=test-exit PORT_BASE=$ports "$ROOT/lab/run.sh" etcd true >"$T/out" 2>&1
)
: >"$T/tries"
! hurried_run || fail "the run passed although etcd never answered"
said "etcd did not become ready"
[ "$(wc -l <"$T/tries")" -le 10 ] || fail "etcd.sh counts tries, not seconds, while it waits for etcd"
free "$ports"

# together REFUSAL NAME BASE NAME BASE: two runs started at once. Without a REFUSAL both get as far as
# their command, because they share nothing. Otherwise one does, and the other says REFUSAL.
together() {
  local refusal=$1 want=2 a b passed=0
  [ -z "$refusal" ] || want=1
  shift
  rm -f "$T"/in.* "$T/release"
  RUN_NAME=$1 PORT_BASE=$2 RUN_ID=test-a "$ROOT/lab/run.sh" etcd "$self" hold >"$T/a" 2>&1 & a=$!
  RUN_NAME=$3 PORT_BASE=$4 RUN_ID=test-b "$ROOT/lab/run.sh" etcd "$self" hold >"$T/b" 2>&1 & b=$!
  while kill -0 "$a" 2>/dev/null && kill -0 "$b" 2>/dev/null; do
    [ "$(find "$T" -name 'in.*' | wc -l)" -lt 2 ] || break
    sleep 0.1
  done
  : >"$T/release"
  wait "$a" && passed=$((passed + 1))
  wait "$b" && passed=$((passed + 1))
  cat "$T/a" "$T/b" >"$T/out"
  [ "$passed" -eq "$want" ] || { cat "$T/out" >&2; fail "$passed of the runs $1:$2 and $3:$4 passed, want $want"; }
  # The reason counts: without the lock one run fails too, but late, when its etcd never gets ready.
  [ -z "$refusal" ] || said "$refusal"
  free "$2"
  free "$4"
}
together "" test-one "$ports" test-two $((ports + 4))
together "another run is using" test-one "$ports" test-one $((ports + 4))
together "is already in use|did not become ready" test-one "$ports" test-two "$ports"
rm -rf "$LAB"/test-{api,dies,exit,one,taken,two}
echo "lab/test.sh: pass"
