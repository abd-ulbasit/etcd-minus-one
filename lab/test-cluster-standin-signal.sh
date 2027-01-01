# shellcheck shell=bash
# The stop signals of lab/test-cluster.sh on the cluster of stand-ins. Sourced by it, beside
# test-cluster-standin.sh, which has the stand-ins, world, up_q, made_up, gone and minus_stopped.
#
# It exists for moments that no hand can hit: a second signal while cleanup starts, a signal between the
# lock and the traps. If it were wrong, up.sh or down.sh could leave a cluster behind.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

# stopped_by NAME STATUS TIMES SIG: SIG, TIMES times in a row, while up.sh waits with its cluster made.
stopped_by() {
  local name=$1 want=$2 times=$3 pid status=0 i
  : >"$CL/slow"
  set -m
  # Not up_q: $! of a function is a shell around the script, and the signals would end only that.
  RUN_ID=q "$TREE/lab/cluster/up.sh" "$name" >"$T/out-$name" 2>&1 &
  pid=$!
  set +m
  until [ -e "$CL/at-$name" ]; do kill -0 "$pid" || bad "up.sh of $name ended early: $(cat "$T/out-$name")"; /bin/sleep 0.05; done
  for ((i = 0; i < times; i++)); do kill "-$4" "$pid" 2>/dev/null || true; done
  wait "$pid" 2>/dev/null || status=$?
  rm "$CL/at-$name"
  [ "$status" -eq "$want" ] || bad "SIG$4 to up.sh: exit $status, want $want: $(cat "$T/out-$name")"
  [ "$(grep -c "of this run is left" "$T/out-$name")" -eq 1 ] || bad "cleanup of $name did not run just once"
  gone "$name"
}
# two_signals: a HUP again and again in a short burst, on several runs at once. Two in a row hit the
# moment that counts too seldom: a burst all but always does. first_signal and signals_elsewhere put
# each of the four signals at fixed places.
two_signals() {
  local n pid pids=() failed=""
  # With job control: without it a shell ignores SIGINT and SIGQUIT in what it starts with "&", and
  # what is ignored at its start a script cannot trap.
  set -m
  for n in 1 2 3 4 5 6; do
    (stopped_by "s-$n" 129 40 HUP) &
    pids+=($!)
  done
  set +m
  for pid in "${pids[@]}"; do wait "$pid" || failed=1; done # all, so that none runs on
  [ -z "$failed" ] || bad "two stop signals leave something behind"
}
# signals_in LINE: a copy of up.sh that gets all four stop signals after LINE, each time it is there.
# shellcheck disable=SC2016 # lines of up.sh
signals_in() {
  local all='for s in HUP INT QUIT TERM; do kill -$s $$; done'
  sed "/^$1\$/a\\
$all" "$ROOT/lab/cluster/up.sh" >"$TREE/lab/cluster/up.sh"
  grep -qF -- "$all" "$TREE/lab/cluster/up.sh" || bad "the signals could not be put after: $1"
}
first_signal() { # each stop signal once; more arrive at the start of cleanup
  local sig
  for sig in HUP:129 INT:130 QUIT:131 TERM:143; do stopped_by "f-${sig#*:}" "${sig#*:}" 1 "${sig%:*}"; done
}

# down_signals: down.sh with a stop signal to its whole group, as from a terminal, while minus stops.
down_signals() {
  local sig pid status
  for sig in HUP INT QUIT TERM; do
    made_up d
    rm -f "$CL/at-d" "$CL/go"
    : >"$CL/hold" # the stop of minus waits until the signal has been sent
    set -m
    "$TREE/lab/cluster/down.sh" d >"$T/out" 2>&1 &
    pid=$!
    set +m
    until [ -e "$CL/at-d" ]; do kill -0 "$pid" || bad "down.sh ended early: $(cat "$T/out")"; /bin/sleep 0.05; done
    kill "-$sig" -- "-$pid"
    : >"$CL/go"
    status=0
    wait "$pid" 2>/dev/null || status=$?
    [ "$status" -eq 0 ] || bad "SIG$sig to down.sh: exit $status: $(cat "$T/out")"
    gone d
    rm "$CL/hold"
  done
}

down_group() {
  down_signals
  sed -i.bak 's/^trap .. HUP INT QUIT TERM # half/trap "" HUP INT TERM # half/' "$TREE/lab/cluster/down.sh"
  caught "SIG(HUP|QUIT) to down.sh" down_signals
  # A handler keeps the script alive and its programs open to the signal, as bash 5 does with SIGQUIT.
  world
  sed -i.bak "s/^trap .. HUP INT QUIT TERM # half/trap '' HUP INT TERM; trap : QUIT # half/" "$TREE/lab/cluster/down.sh"
  caught "minus did not end well" down_signals
}
# shellcheck disable=SC2016 # lines of up.sh
signals_at_cleanup() {
  signals_in '  local status=\$.*'
  first_signal
  sed -i.bak 's/trap "" HUP INT QUIT TERM; trap - EXIT;/trap - EXIT;/' "$TREE/lab/cluster/up.sh"
  caught "want (129|130|131|143)" first_signal
  world
  signals_in '  local status=\$.*'
  sed -i.bak 's/trap - EXIT; //' "$TREE/lab/cluster/up.sh"
  caught "did not run just once" first_signal
}
# A cleanup after a failure, not after a signal, must not be stopped either. Nor an up.sh that is done.
# shellcheck disable=SC2016 # lines of up.sh
signals_elsewhere() {
  : >"$CL/ss" # a failure, and the signals at the first line of cleanup
  signals_in '  local status=\$.*'
  exits 129 "minus has no connection to etcd" up_q first
  gone first
  world
  : >"$CL/ss"
  signals_in "  trap '' HUP INT.* TERM" # the line of cleanup, whatever it names
  refused_cluster "minus has no connection to etcd" late
  sed -i.bak "s/^  trap '' HUP INT QUIT TERM\$/  :/" "$TREE/lab/cluster/up.sh"
  caught "exit (129|130|131|143), want 1" refused_cluster "minus has no connection to etcd" late
  world
  signals_in 'up=1'
  exits 0 "^up: cluster em1-kept" up_q kept
  sed -i.bak '/# from here on the cluster is the caller/d' "$TREE/lab/cluster/up.sh"
  caught "exit (129|130|131|143), want 0" exits 0 "^up: cluster em1-kept2" up_q kept2
  world
  signals_in 'echo "\$\$" >"\$LOCK".*' # between taking the lock and setting the traps
  exits 0 "^up: cluster em1-early" up_q early
  sed -i.bak '/# between taking the lock and setting the traps/d' "$TREE/lab/cluster/up.sh"
  caught "exit (129|130|131|143), want 0" exits 0 "^up: cluster em1-early2" up_q early2
}
