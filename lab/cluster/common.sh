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

# A program that sets a handler of its own, as the docker client may, can end at a signal that its
# script ignores. So in cleanup and down.sh an answer that failed is no answer: they ask again.

# ask COMMAND...: run it until it succeeds, and print what it printed then. It gives up 10 seconds
# after the first failure (a stop signal comes once a second at most, so that is many tries) and then
# says what the last try said. ASK_SECONDS changes the 10, for the tests.
ask() {
  local out said end=""
  said=$(mktemp) || return 1
  until out=$("$@" 2>"$said"); do
    end=${end:-$((SECONDS + ${ASK_SECONDS:-10}))}
    [ "$SECONDS" -lt "$end" ] || { tail -n 3 "$said" >&2; rm -f "$said"; return 1; }
    sleep 0.2
  done
  rm -f "$said"
  [ -z "$out" ] || printf '%s\n' "$out"
}

# ours ID: did a run in this folder make it? Only such a container mounts this folder. The name alone
# does not say it: another checkout, or a person, may use the same one. 0: it did. 1: it did not.
# 2: Docker did not say.
ours() {
  local binds bind
  binds=$(docker inspect -f '{{range .HostConfig.Binds}}{{println .}}{{end}}' "$1") || return 2
  while IFS= read -r bind; do
    case $bind in "$NODEDIR:/em1" | "$NODEDIR:/em1:"*) return 0 ;; esac
  done <<<"$binds"
  return 1
}

# whose ID: says "ours" or "other". It fails if Docker did not say, so that "ask" can ask again.
whose() {
  local status=0
  ours "$1" || status=$?
  case $status in 0) echo ours ;; 1) echo other ;; *) return 1 ;; esac
}

# around_minus: who but minus has a connection to a client port of etcd in the node. A good cluster
# gives nothing. It fails, and says why, if the node does not answer. No line at all is a failure: then ss did not even see minus. (With others there and
# minus not, they are what to say.) One write that passes through minus does not show that all do.
around_minus() {
  local clients
  clients=$(docker exec "$NODE" ss -Htnp state established '( dport = :2378 or dport = :2379 )') ||
    { echo "cannot ask the node who is connected to etcd" >&2; return 1; }
  [ -n "$clients" ] || { echo "minus has no connection to etcd" >&2; return 1; }
  grep -v '"minus"' <<<"$clients" || true
}

# remove_ours: delete our containers and their volumes, and look again until three looks in a row find
# none. Docker may still be making a container for a kind that has just been stopped. A look that
# Docker did not answer in full is not one of the three. The network "kind" stays: every kind cluster
# on the machine shares it.
# What Docker says goes through "say": its client ends at a message that nobody can read, before it has
# done anything, also where SIGPIPE is ignored.
# REMOVE_SECONDS changes its 120 seconds, for the tests.
remove_ours() {
  local quiet=0 end=$((SECONDS + ${REMOVE_SECONDS:-120})) ids id found owner words
  while [ "$quiet" -lt 3 ]; do
    # The reason, if it is that Docker does not answer: "ask" says it.
    [ "$SECONDS" -lt "$end" ] || { ASK_SECONDS=0 ask containers >/dev/null || true; return 1; }
    found=""
    ids=$(containers 2>/dev/null) || found=1
    for id in $ids; do
      owner=0
      ours "$id" 2>/dev/null || owner=$?
      [ "$owner" -ne 1 ] || continue
      found=1
      [ "$owner" -ne 0 ] || words=$(docker rm -f -v "$id" 2>&1) || say "$words" # the next look says whether it worked
    done
    if [ -n "$found" ]; then quiet=0; else quiet=$((quiet + 1)); fi
    sleep 1
  done
}
