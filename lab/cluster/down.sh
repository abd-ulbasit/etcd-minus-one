#!/usr/bin/env bash
# Take away the cluster that lab/cluster/up.sh NAME made. Usage: lab/cluster/down.sh NAME
# It stops minus first, so that its log gets the end line, then removes the node and its volume, the
# kubeconfig and the lock. The logs stay in .lab/cluster-NAME/node. It fails, after removing all, if
# minus had ended before: such a run shows nothing. It never removes what this folder did not make.
#
# It exists so that no cluster is left behind. If it were wrong, it could delete another project's
# containers, or cut off the log of minus and let that pass.
set -euo pipefail
trap '' HUP INT QUIT TERM # half a removal would leave a cluster
[ $# -eq 1 ] || { echo "usage: lab/cluster/down.sh NAME" >&2; exit 2; }
# shellcheck source=lab/cluster/common.sh
source "$(dirname "$0")/common.sh" "$1"
fail() { echo "down.sh: $1" >&2; exit 1; }

# An up.sh that still works would make the cluster again behind our back.
pid=$(cat "$LOCK" 2>/dev/null || true)
if [ -n "$pid" ]; then
  line=$(command_of "$pid") || fail "no answer from ps about process $pid, which may be up.sh $NAME: try again"
  [[ "$line " != *[/\ ]"up.sh $NAME "* ]] ||
    fail "lab/cluster/up.sh $NAME still runs (process $pid): stop it, and it removes its cluster itself"
fi

found=$(ask containers) || fail "cannot ask Docker for the cluster $CLUSTER"
mine="" other=""
for id in $found; do
  owner=$(ask whose "$id") || fail "cannot ask Docker who made the container $id"
  if [ "$owner" = ours ]; then mine=$id; else other=$id; fi
done

# It says a state, and fails if the node did not: "is-active" itself fails for every state but one.
# shellcheck disable=SC2329 # "ask" runs it
minus_state() {
  local state
  state=$(docker exec "$1" systemctl is-active minus.service 2>/dev/null) || true
  [ -n "$state" ] && echo "$state"
}

status=0
if [ -n "$mine" ]; then
  state=$(ask minus_state "$mine") || state=unknown
  if [ "$state" = active ]; then
    ask docker exec "$mine" systemctl stop minus.service || true # the end line says whether it went well
    [[ $(tail -n 1 "$NODEDIR/minus.jsonl") == *'"kind":"end"'* ]] ||
      { echo "down.sh: minus did not end well: minus.jsonl has no end line" >&2; status=1; }
  elif [ "$state" = unknown ]; then
    echo "down.sh: could not ask whether minus runs" >&2
    status=1
  else
    echo "down.sh: minus ended before the cluster was taken down" >&2
    status=1
  fi
fi
remove_ours || fail "could not remove the cluster $CLUSTER: try again"
rm -rf "${KUBECONFIG:?}" "${KUBECACHEDIR:?}" "${LOCK:?}"
[ -z "$other" ] || fail "a container of a cluster $CLUSTER is there that this folder did not make: left alone"
echo "down: no cluster $CLUSTER of this folder is left"
exit "$status"
