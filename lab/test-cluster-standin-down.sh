# shellcheck shell=bash
# What down.sh says of a run, and how long it asks Docker, on the cluster of stand-ins. Sourced by
# lab/test-cluster.sh, beside test-cluster-standin.sh, which has the stand-ins, world, made_up and gone.
#
# It exists because the exit status of down.sh says whether a run counts. If it were wrong, a run whose
# minus had died could pass, or a good one be thrown away.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

down_ends() { exits "$1" "$2" "$TREE/lab/cluster/down.sh" "$3"; } # STATUS TEXT NAME
# broken FILE SED TEXT CHECK...: CHECK, in a fresh world with lab/FILE changed by SED, fails with TEXT.
broken() {
  local file=$1 edit=$2 text=$3
  shift 3
  world
  sed -i.bak "$edit" "$TREE/lab/$file"
  ! cmp -s "$TREE/lab/$file" "$TREE/lab/$file.bak" || bad "could not plant into $file: $edit"
  caught "$text" "$@"
}

gone_node() { # it went before down.sh came, and nothing had stopped minus
  made_up a
  rm "$CL/em1-a"
  down_ends 1 "minus ended before" a
}
ended_itself() { # with an end line, but not stopped by down.sh
  made_up b
  echo '{"kind":"end"}' >>"$TREE/.lab/cluster-b/node/minus.jsonl"
  echo inactive >"$CL/state-b"
  down_ends 1 "minus ended before" b
  gone b
}
log_gone() { # STATE NAME: the node is there and the log of minus is not
  made_up "$2"
  rm "$TREE/.lab/cluster-$2/node/minus.jsonl"
  echo "$1" >"$CL/state-$2"
  down_ends 1 "minus" "$2"
  gone "$2"
}
old_note() { # up.sh must not keep the note of an earlier run of the name
  mkdir -p "$TREE/.lab/cluster-i" && : >"$TREE/.lab/cluster-i/minus-stopped"
  exits 0 "^up: cluster em1-i" up_q i
  [ ! -e "$TREE/.lab/cluster-i/minus-stopped" ] || bad "up.sh left the note of an earlier run"
}
# second_call STATE STATUS TEXT NAME: the removal fails, then down.sh is called again. With 0 seconds
# for it, it fails at once.
second_call() {
  made_up "$4"
  echo "$1" >"$CL/state-$4"
  REMOVE_SECONDS=0 down_ends 1 "could not remove" "$4"
  echo inactive >"$CL/state-$4" # by now minus does not run
  down_ends "$2" "$3" "$4"
  gone "$4"
}
# shellcheck disable=SC2016 # lines of down.sh
down_judges() {
  gone_node
  ended_itself
  second_call failed 1 "minus ended before" c
  second_call active 0 "^down: no cluster" d
  mkdir -p "$TREE/.lab/cluster-never/node" # nothing was ever started
  down_ends 0 "^down: no cluster" never
  made_up e # the note that minus was stopped is not enough without the end line
  : >"$TREE/.lab/cluster-e/minus-stopped"
  rm "$CL/em1-e"
  down_ends 1 "minus ended before" e
  log_gone active h
  log_gone failed j
  old_note
  broken cluster/up.sh 's/^rm -rf "${RUN:?}"$/:/' "left the note" old_note
  broken cluster/down.sh 's/status=1$/status=0/' "exit 0, want 1" ended_itself
  broken cluster/down.sh 's/: >"$stopped"/:/' "exit 1, want 0" second_call active 0 "^down: no cluster" f
  broken cluster/down.sh 's/"${KUBECONFIG:?}" //' "kubeconfig of b is left" ended_itself
}

stopped_node() { # it is there and does not run: that is an answer, and one question is enough
  made_up s
  : >"$CL/stopped-s"
  : >"$CL/calls"
  ASK_SECONDS=1 down_ends 1 "minus ended before" s
  gone s
  [ "$(grep -c is-active "$CL/calls")" -eq 1 ] || bad "down.sh asked a stopped node again"
}
# no_daemon: 10 seconds of tries, and what Docker said once. "sleep" moves the clock on by 4 seconds.
no_daemon() {
  local tries
  made_up o
  : >"$CL/nodaemon"
  : >"$CL/calls"
  # shellcheck disable=SC2329 # down.sh calls it
  (sleep() { SECONDS=$((SECONDS + 4)); }
    export -f sleep
    down_ends 1 "cannot ask Docker for the cluster em1-o" o)
  rm "$CL/nodaemon"
  tries=$(grep -c . "$CL/calls")
  [ "$tries" -ge 3 ] && [ "$tries" -le 5 ] || bad "down.sh tried $tries times in 10 seconds of 4 each"
  [ "$(grep -c "Cannot connect" "$T/out")" -eq 1 ] || bad "down.sh did not say once what Docker said"
}
# slow_try: the time starts at the first failure. A stop that takes long and then fails is asked again.
# The failing call takes 2.5 s and the limit is 2, so a slower machine changes nothing.
slow_try() {
  made_up w
  : >"$CL/slow-fail"
  echo 1 >"$CL/fail-stop"
  ASK_SECONDS=2 down_ends 0 "^down: no cluster" w
  rm "$CL/slow-fail"
}
asks_briefly() {
  stopped_node
  no_daemon
  slow_try
  broken cluster/common.sh 's/ASK_SECONDS:-10}/ASK_SECONDS:-120}/' "tried [0-9]+ times" no_daemon
  broken cluster/down.sh 's/echo stopped/false/' "exit 1, want|asked a stopped node|does not say" stopped_node
}

# three_in_a_row: the container comes back at the 3rd and at the 6th look, so the 9th is the first
# that ends three quiet ones in a row.
three_in_a_row() {
  made_up q
  rm -f "$CL/em1-q" "$CL/looks"
  echo "3 6" >"$CL/comes"
  removing q
  [ ! -e "$CL/em1-q" ] && [ "$(cat "$CL/looks")" -eq 9 ] ||
    bad "remove_ours ended after $(cat "$CL/looks") looks, want 9"
}
# shellcheck disable=SC2016 # lines of common.sh
looks_in_a_row() {
  three_in_a_row
  broken cluster/common.sh 's/"$quiet" -lt 3/"$quiet" -lt 1/' "after 1 looks" three_in_a_row
  broken cluster/common.sh 's/then quiet=0; else/then :; else/' "after 4 looks" three_in_a_row
}
