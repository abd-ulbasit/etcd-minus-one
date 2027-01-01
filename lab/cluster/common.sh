# shellcheck shell=bash
# What up.sh and down.sh share: the names of one cluster, and how to tell its containers from others.
# Source it with the cluster's name, do not run it.
#
# It exists so that both agree on what belongs to a run. Other projects use Docker on the same
# machines: if this were wrong, a script could delete their containers, or leave ours behind.
# shellcheck disable=SC2034  # the variables are used by the scripts that source this file

# The name becomes part of a folder, a lock and a node's host name.
if ! [[ ${1:-} =~ ^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$ ]]; then
  echo "cluster name '${1:-}': want 1 to 32 small letters, digits and dashes, with no dash at either end" >&2
  exit 2
fi
NAME=$1
RUN_NAME=cluster-$NAME
# shellcheck source=lab/env.sh
source "$(dirname "${BASH_SOURCE[0]}")/../env.sh"
CLUSTER=em1-$NAME
NODE=$CLUSTER-control-plane
# Without links in the path: this exact text is how a container of ours is known again.
NODEDIR=$(cd -P "$ROOT" && pwd)/.lab/$RUN_NAME/node
LOCK=$LAB/$RUN_NAME.lock

# containers: every container that Docker has under this cluster's name, ours or not. It fails if
# Docker cannot say, so that no answer never reads as no container.
containers() { docker ps -aq --filter "label=io.x-k8s.kind.cluster=$CLUSTER"; }

# ours ID: did a run in this folder make it? Only such a container mounts this folder. The name alone
# does not say it: another checkout, or a person, may use the same one.
ours() {
  local bind
  while IFS= read -r bind; do
    case $bind in "$NODEDIR:/em1" | "$NODEDIR:/em1:"*) return 0 ;; esac
  done < <(docker inspect -f '{{range .HostConfig.Binds}}{{println .}}{{end}}' "$1" 2>/dev/null)
  return 1
}

# around_minus: who but minus has a connection to a client port of etcd in the node. A good cluster
# gives nothing. One write that passes through minus does not show that all do.
around_minus() {
  local clients
  clients=$(docker exec "$NODE" ss -Htnp state established '( dport = :2378 or dport = :2379 )') || return 1
  grep -v '"minus"' <<<"$clients" || true
}

# remove_ours: delete our containers and their volumes, and look again until three looks in a row find
# none. Docker may still be making a container for a kind that has just been stopped. The network
# "kind" stays: every kind cluster on the machine shares it.
remove_ours() {
  local quiet=0 end=$((SECONDS + 120)) ids id found
  while [ "$quiet" -lt 3 ]; do
    [ "$SECONDS" -lt "$end" ] || return 1
    ids=$(containers) || return 1
    found=""
    for id in $ids; do
      ours "$id" || continue
      found=1
      docker rm -f -v "$id" >/dev/null || true # the next look says whether it worked
    done
    if [ -n "$found" ]; then quiet=0; else quiet=$((quiet + 1)); fi
    sleep 1
  done
}
