# shellcheck shell=bash
# The stop signals of lab/test-cluster.sh, on real clusters. Sourced by it, after test-cluster-real.sh,
# which has ids, volumes, node and nothing_left.
#
# It exists because a run is often stopped by hand. If it were wrong, a signal could leave a cluster.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

# signal SIG STATUS WHEN: a stop signal at that point. Ctrl-C goes to the whole group, as from a terminal.
folder_there() { [ -d "$LAB/cluster-tc-sig/node" ]; } # after the traps are set
node_there() { [ -n "$(ids tc-sig)" ]; }
kubeadm_at_work() { node tc-sig test -f /etc/kubernetes/manifests/kube-apiserver.yaml 2>/dev/null; }
start_up() {
  before=$(volumes)
  rm -rf "$LAB/cluster-tc-sig/node" # or folder_there would see that of the last run
  set -m # or a shell in the background could not be sent Ctrl-C
  "$up" tc-sig >"$T/out" 2>&1 &
  pid=$!
  set +m
  until "$1"; do
    kill -0 "$pid" 2>/dev/null || { cat "$T/out" >&2; bad "up.sh ended before $1"; }
    sleep 0.2
  done
}
signal() {
  local status=0 to from
  start_up "$3"
  to=$pid
  [ "$1" != INT ] || to=-$pid
  from=$SECONDS
  kill "-$1" -- "$to"
  wait "$pid" || status=$?
  [ "$status" -eq "$2" ] || { cat "$T/out" >&2; bad "SIG$1 at $3: exit $status, want $2"; }
  nothing_left tc-sig "$before"
  echo "SIG$1 when $3: exit $status, nothing left after $((SECONDS - from))s"
}
signal HUP 129 folder_there
signal INT 130 node_there
signal TERM 143 kubeadm_at_work

# The plant for these: SIGKILL, which nothing can act on, leaves all there. down.sh then removes it.
start_up kubeadm_at_work
kill -9 "$pid"
pkill -9 -f "create cluster --name em1-tc-sig " || bad "no kind was at work"
{ wait "$pid" || true; } 2>/dev/null
caught "is left" nothing_left tc-sig "$before"
"$down" tc-sig >"$T/out" 2>&1 || true
nothing_left tc-sig "$before"
