# shellcheck shell=bash
# The part of lab/test-cluster.sh that takes up.sh and down.sh through a cluster of stand-ins. Sourced
# by it, after test-cluster-quick.sh, which has stand and fresh. The checks with stop signals are in
# test-cluster-standin-signal.sh.
#
# It exists for what a real cluster cannot be made to do at will: answer nothing about who is connected
# to etcd, wait while two stop signals arrive, or fail a call once. If it were wrong, these would pass
# unseen.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

# cluster_stands: the stand-ins, in which a cluster is a file in $CL with its name.
# shellcheck disable=SC2016 # the stand-ins expand what stands in single quotes
cluster_stands() {
  mkdir -p "$T/stand"
  right_sums
  stand go 'while [ "$1" != -o ]; do shift; done; : >"$2"'
  stand sudo 'exit 1' # the real one would change the machine that runs this
  stand curl 'while [ "$1" != -o ]; do shift; done; cp "$CL/kind" "$2"'
  stand sleep 'exec /bin/sleep 0.1' # up.sh waits a second at a time
  stand docker 'last=${!#}
echo "$*" >>"$CL/calls"
[ ! -e "$CL/nodaemon" ] || { echo "Cannot connect to the Docker daemon" >&2; exit 1; }
# A call that is to fail: fail-KEY holds how many more times it does.
case "$*" in
  *" journalctl "*) key=journal ;;
  *"systemctl is-active"*) key=is-active ;;
  *"systemctl stop"*) key=stop ;;
  *) key=$1 ;;
esac
left=0 # "read", here and below: a "cat" for each call would make the test slow
[ ! -e "$CL/fail-$key" ] || read -r left <"$CL/fail-$key"
[ "$left" -eq 0 ] || { echo $((left - 1)) >"$CL/fail-$key"; [ ! -e "$CL/slow-fail" ] || /bin/sleep 2.5; exit 1; }
case $1 in
  version) echo amd64 ;;
  ps) n=${last##*cluster=}
    # With "comes", a container is there again at these looks, as one that Docker was still making.
    if [ -e "$CL/comes" ]; then
      looks=0; [ ! -e "$CL/looks" ] || read -r looks <"$CL/looks"
      looks=$((looks + 1)); echo "$looks" >"$CL/looks"
      read -r comes <"$CL/comes"; [[ " $comes " != *" $looks "* ]] || : >"$CL/$n"
    fi
    [ ! -e "$CL/$n" ] || echo "$n" ;;
  inspect) n=${last#em1-}; n=${n%-control-plane}; [ -e "$CL/em1-$n" ] || exit 1
    [[ "$*" != *State.Running* ]] || { [ -e "$CL/stopped-$n" ] && echo false || echo true; exit; }
    [ ! -e "$CL/bind-$n" ] || { cat "$CL/bind-$n"; exit; } # a container of another folder
    echo "$TREE/.lab/cluster-$n/node:/em1" ;;
  rm) rm -f "$CL/$last" ;;
  exec) n=${2#em1-}; n=${n%-control-plane}; node=$TREE/.lab/cluster-$n/node
    [ ! -e "$CL/stopped-$n" ] || { echo "container is not running" >&2; exit 1; }
    case "$*" in
      *"systemctl is-"*) state=active; [ ! -e "$CL/state-$n" ] || read -r state <"$CL/state-$n"
        echo "$state" ;;
      *"ss -Htnp"*) cat "$CL/ss" # and from now on the calls in later-KEY fail
        for f in "$CL"/later-*; do [ ! -e "$f" ] || mv "$f" "$CL/fail-${f##*/later-}"; done ;;
      *" journalctl "*) echo "the journal of the node" ;;
      *condition=Ready*) [ ! -e "$CL/slow" ] || { : >"$CL/at-$n"; exec /bin/sleep 60; } ;; # the signal ends it
      *"delete configmap"*) [ -z "${LEAVES:-}" ] || "$LEAVES" ;; # see unread
      *"create configmap"*) echo "\"op\":\"put\",\"key\":\"/registry/configmaps/default/$last\"" >>"$node/minus.jsonl" ;;
      # With "hold" the stop of minus takes until "go", and minus ends well only if a program that
      # down.sh has started ignores each stop signal: bash 5 ignores SIGQUIT by itself, its programs
      # do not.
      *"systemctl stop"*) : >"$CL/at-$n"
        while [ -e "$CL/hold" ] && [ ! -e "$CL/go" ]; do /bin/sleep 0.05; done
        for s in HUP INT QUIT TERM; do /usr/bin/perl -e "kill q($s), \$\$" || exit 0; done
        [ ! -e "$node/minus.jsonl" ] || echo "{\"kind\":\"end\"}" >>"$node/minus.jsonl" ;; # no log, no line
    esac ;;
esac'
}

# world: a fresh copy of lab/ and no cluster, in $T, which each group of checks has for itself.
world() {
  fresh
  TREE=$(cd -P "$T/tree" && pwd) CL=$T/cl
  export TREE CL
  rm -rf "$CL" && mkdir -p "$CL"
  cat >"$CL/kind" <<'END'
#!/bin/bash
while [ "$1" != --name ]; do shift; done; name=$2
while [ "$1" != --config ]; do shift; done
: >"$CL/$name"
: >"$KUBECONFIG"
# With "taken", the name went to another folder's container meanwhile, and kind fails.
[ ! -e "$CL/taken" ] || { echo /elsewhere/node:/em1 >"$CL/bind-${name#em1-}"; echo 1 >"$CL/fail-inspect"; exit 1; }
echo '{"run":"q","part":"B"}' >"${2%/kind.yaml}/node/minus.jsonl"
END
  minus_alone
}
to_etcd() { printf 'users:(("%s",pid=1,fd=3))\n' "$@" >"$CL/ss"; }
minus_alone() { to_etcd minus; }
up_q() { RUN_ID=q "$TREE/lab/cluster/up.sh" "$@"; }
# made_up NAME: what a good up.sh leaves, written by hand: much quicker, where down.sh is looked at.
made_up() {
  rm -rf "$TREE/.lab/cluster-$1"
  mkdir -p "$TREE/.lab/cluster-$1/node"
  echo '{"run":"q","part":"B"}' >"$TREE/.lab/cluster-$1/node/minus.jsonl"
  : >"$TREE/.lab/cluster-$1/kubeconfig"
  : >"$CL/em1-$1" && : >"$TREE/.lab/cluster-$1.lock"
}
gone() { # NAME
  [ ! -e "$CL/em1-$1" ] && [ ! -e "$TREE/.lab/cluster-$1.lock" ] || bad "the cluster or the lock of $1 is left"
  [ ! -e "$TREE/.lab/cluster-$1/kubeconfig" ] || bad "the kubeconfig of $1 is left"
}
minus_stopped() { # NAME: down.sh has stopped minus, and did not just remove the node
  [[ $(tail -n 1 "$TREE/.lab/cluster-$1/node/minus.jsonl") == *'"kind":"end"'* ]] ||
    bad "down.sh removed $1 and did not stop minus"
}
refused_cluster() { # TEXT NAME: up.sh fails, says TEXT and leaves nothing
  exits 1 "$1" up_q "$2"
  gone "$2"
}

# A docker client can end at a signal although the script ignores it. So in cleanup and down.sh an
# answer that failed is no answer: they ask again.
# failed_twice KEY...: the cleanup of a failed up.sh, and down.sh, while two calls of one kind fail.
failed_twice() {
  local key
  for key in "$@"; do
    case $key in
      is-active | stop) ;; # only down.sh asks these
      *) echo 2 >"$CL/later-$key"
        to_etcd minus kube-apiserver
        refused_cluster "1 connections to etcd are not of minus" "c-$key"
        minus_alone
        [ "$key" != journal ] || grep -q "the journal of the node" "$TREE/.lab/cluster-c-$key/node.log" ||
          bad "the journal of the node was not saved" ;;
    esac
    [ "$key" != journal ] || continue # only up.sh asks for it
    made_up "d-$key"
    echo 2 >"$CL/fail-$key"
    exits 0 "^down: no cluster" "$TREE/lab/cluster/down.sh" "d-$key"
    gone "d-$key"
    minus_stopped "d-$key"
  done
}
# removing NAME: remove_ours by itself, as up.sh and down.sh call it.
# shellcheck disable=SC2016 # that shell expands them
removing() { bash -c 'set -euo pipefail; source "$1" "$2"; remove_ours' _ "$TREE/lab/cluster/common.sh" "$1"; }
# remove_alone: remove_ours while Docker fails three looks in a row, as many as the quiet ones it ends
# on, and while it has not yet said that a container is another's.
remove_alone() {
  local key
  for key in ps inspect; do
    made_up "r-$key"
    echo 3 >"$CL/fail-$key"
    removing "r-$key"
    [ ! -e "$CL/em1-r-$key" ] || bad "three failed $key read as three looks that found nothing"
  done
  made_up far
  echo /elsewhere/node:/em1 >"$CL/bind-far"
  echo 2 >"$CL/fail-inspect"
  removing far
  [ -e "$CL/em1-far" ] || bad "removed a container before Docker said whose it is"
}
# never_answers: it ends with an error after the time limit, and keeps the lock, so that down.sh can be
# run again.
never_answers() {
  export ASK_SECONDS=1
  made_up n
  echo 1000000 >"$CL/fail-ps"
  exits 1 "cannot ask Docker for the cluster em1-n" "$TREE/lab/cluster/down.sh" n
  [ -e "$TREE/.lab/cluster-n.lock" ] || bad "down.sh gave up and removed the lock"
  rm "$CL/fail-ps"
  echo 1000000 >"$CL/fail-inspect"
  exits 1 "cannot ask Docker who made the container em1-n" "$TREE/lab/cluster/down.sh" n
  rm "$CL/fail-inspect"
  echo 1000000 >"$CL/fail-is-active"
  exits 1 "could not ask whether minus runs" "$TREE/lab/cluster/down.sh" n
  gone n
  rm "$CL/fail-is-active"
  export REMOVE_SECONDS=1
  echo 1000000 >"$CL/later-rm"
  to_etcd minus kube-apiserver
  exits 1 "could not remove the cluster em1-m: run" up_q m
  [ -e "$CL/em1-m" ] && [ -e "$TREE/.lab/cluster-m.lock" ] || bad "the cluster or the lock of m is gone"
  no_daemon_left
  broken cluster/common.sh 's/ASK_SECONDS=0 ask containers >.dev.null || true; //' "does not say: Cannot connect" no_daemon_left
}
# no_daemon_left: remove_ours gives up because Docker is down, and says so.
no_daemon_left() {
  made_up g
  : >"$CL/nodaemon"
  REMOVE_SECONDS=0 exits 1 "Cannot connect to the Docker daemon" removing g
  rm "$CL/nodaemon"
}
# without_retries: failed_twice fails if "ask" gives up at once, if a failed "inspect" reads as "not
# ours", or if remove_ours gives up at a failed look.
# shellcheck disable=SC2016 # lines of common.sh
without_retries() {
  local plant key common
  for plant in 'ps /^ask()/,/^}/s/\[ "$SECONDS" -lt "$end" \] ||/false ||/' \
    'inspect s/|| return 2$/|| return 1/' 'ps s/|| found=1$/|| return 1/'; do
    world
    common=$TREE/lab/cluster/common.sh key=${plant%% *}
    sed -i.bak "${plant#* }" "$common"
    ! cmp -s "$common" "$common.bak" || bad "could not plant: $plant"
    caught "cluster or the lock of|did not make|cannot ask Docker" failed_twice "$key"
  done
}

# The groups of quick_cluster, here and in the other file. Each has its own world, and they run side
# by side.
the_ordinary_run() {
  exits 0 "^up: cluster em1-ok" up_q ok
  [ -e "$CL/em1-ok" ] || bad "up.sh took its own cluster away"
  exits 0 "^down: no cluster" "$TREE/lab/cluster/down.sh" ok
  gone ok
  made_up other
  echo /elsewhere/node:/em1 >"$CL/bind-other"
  exits 1 "that this folder did not make: left alone" "$TREE/lab/cluster/down.sh" other
  [ -e "$CL/em1-other" ] || bad "down.sh removed a container of another folder"
  : >"$CL/taken"
  exits 1 "kind could not make the cluster" up_q late
  [ -e "$CL/em1-late" ] && [ ! -e "$TREE/.lab/cluster-late/node.log" ] ||
    bad "up.sh removed or read a container of another folder"
  rm "$CL/taken"
  : >"$CL/ss" # ss shows nothing at all, not even minus
  refused_cluster "minus has no connection to etcd" none
  ! grep -q "cannot ask" "$T/out" || bad "up.sh gives two reasons for one refusal: $(cat "$T/out")"
  to_etcd minus kube-apiserver
  refused_cluster "1 connections to etcd are not of minus" half
  to_etcd kube-apiserver # the API server goes straight to etcd: minus has no client, so no connection
  refused_cluster "1 connections to etcd are not of minus" past
  sed '/minus has no connection/d' "$ROOT/lab/cluster/common.sh" >"$TREE/lab/cluster/common.sh"
  : >"$CL/ss"
  caught "exit 0, want 1" refused_cluster "minus has no connection to etcd" none
}
docker_that_fails() {
  failed_twice ps inspect journal is-active stop
  remove_alone
  without_retries
}
quick_cluster() {
  local T=$T/cluster group pid failed="" pids=()
  local PATH=$T/stand:$PATH
  export PATH
  cluster_stands
  set -m # or the groups, and all that they start, would ignore SIGINT and SIGQUIT
  for group in the_ordinary_run docker_that_fails never_answers two_signals down_group \
    signals_at_cleanup signals_elsewhere down_judges asks_briefly looks_in_a_row unread_group; do
    (T=$T/$group; mkdir -p "$T"; world; "$group") &
    pids+=($!)
  done
  set +m
  for pid in "${pids[@]}"; do wait "$pid" || failed=1; done # all, so that none runs on
  [ -z "$failed" ] || bad "a check with the cluster of stand-ins failed"
}
