#!/usr/bin/env bash
# Take away the cluster that lab/cluster/up.sh NAME made. Usage: lab/cluster/down.sh NAME
# It stops minus first, so that its log gets the end line, then removes the node and its volume, the
# kubeconfig and the lock. The logs stay in .lab/cluster-NAME/node. It fails, after removing all, if the
# run shows nothing: minus had started, and down.sh did not stop it and see the end line, now or in an
# earlier call. It never removes what this folder did not make.
#
# It exists so that no cluster is left behind. If it were wrong, it could delete another project's
# containers, or cut off the log of minus and let that pass.
set -euo pipefail
trap '' HUP INT QUIT TERM # half a removal would leave a cluster
trap '' PIPE              # and a message that nobody can read must not end it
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

# minus_state ID: it says a state, and fails if Docker did not say. ("is-active" itself fails for every
# state but one.) A node that is there and does not run is an answer too.
# shellcheck disable=SC2329 # "ask" runs it
minus_state() {
  local state running
  state=$(docker exec "$1" systemctl is-active minus.service) || true
  [ -z "$state" ] || { echo "$state"; return; }
  running=$(docker inspect -f '{{.State.Running}}' "$1") || return 1
  [ "$running" = false ] && echo stopped
}

# The run is good only if this script stopped a running minus and then saw the end line. It writes that
# down, for a second call, or one that finds the node gone. up.sh starts with an empty folder.
stopped=$RUN/minus-stopped
ended() { [[ $(tail -n 1 "$NODEDIR/minus.jsonl" 2>/dev/null) == *'"kind":"end"'* ]]; }
why="minus ended before the cluster was taken down"
if [ -n "$mine" ]; then
  state=$(ask minus_state "$mine") || state=unknown
  if [ "$state" = active ]; then
    ask docker exec "$mine" systemctl stop minus.service || true # the end line says whether it went well
    why="minus did not end well: minus.jsonl has no end line"
    ! ended || : >"$stopped"
  elif [ "$state" = unknown ]; then
    why="could not ask whether minus runs"
  fi
fi
status=0
# A node that is there is judged, with its log or without. With no node and no minus.jsonl, nothing was
# ever started.
if { [ -n "$mine" ] || [ -f "$NODEDIR/minus.jsonl" ]; } && ! { [ -f "$stopped" ] && ended; }; then
  say "down.sh: $why"
  status=1
fi
remove_ours || fail "could not remove the cluster $CLUSTER: try again"
rm -rf "${KUBECONFIG:?}" "${KUBECACHEDIR:?}" "${LOCK:?}"
[ -z "$other" ] || fail "a container of a cluster $CLUSTER is there that this folder did not make: left alone"
echo "down: no cluster $CLUSTER of this folder is left" || true # the status is about the run
exit "$status"
