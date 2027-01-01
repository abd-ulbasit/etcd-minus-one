#!/usr/bin/env bash
# Make one kind cluster of one node, with minus between its API server and its etcd.
# Usage: lab/cluster/up.sh NAME [flags of minus]. lab/cluster/down.sh NAME takes it away.
# Everything of the run is in .lab/cluster-NAME/. The node has its folder node/ as /em1: minus.jsonl,
# minus.log, requests.log and audit/audit.log are there. The kubeconfig holds a key and is not part of
# a run. RUN_ID names the run in minus.jsonl; without it one is made up. CLUSTER_FILES names another
# folder for the node's files, which only lab/test-cluster.sh does, to plant mistakes.
#
# It exists so that every run in a cluster is set up the same way. If it were wrong, the API server
# could go around minus, a second minus could wipe the log of the first, or the audit log could lack
# what the run is judged on.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
[ $# -ge 1 ] || { echo "usage: lab/cluster/up.sh NAME [flags of minus]" >&2; exit 2; }
# shellcheck source=lab/cluster/common.sh
source "$here/common.sh" "$1"
shift
files=${CLUSTER_FILES:-$here}

refuse() { echo "up.sh: $1" >&2; exit 2; }
fail() { echo "up.sh: $1" >&2; exit 1; }

# The flags go to minus as they are. systemd splits them on spaces and reads quotes and $ its own way.
odd='[!A-Za-z0-9._:/=-]'
for flag in "$@"; do
  [[ -n $flag && $flag != *$odd* ]] || refuse "flag '$flag' of minus: only plain words are understood"
  case ${flag%%=*} in
    -listen | --listen | -etcd | --etcd | -requests | --requests | -log | --log | -run | --run | -part | --part)
      refuse "${flag%%=*} is set by up.sh, not by hand" ;;
  esac
done
run_id=${RUN_ID:-$NAME-$(openssl rand -hex 6)}
[[ $run_id =~ ^[A-Za-z0-9._-]+$ ]] || refuse "RUN_ID '$run_id': want letters, digits, dot, dash or underscore"

# On a Mac, Docker's machine shares nothing outside the home folder, and says nothing about it: the
# node would get empty folders, and the logs would stay inside the machine.
if [ "$(uname -s)" = Darwin ]; then
  home=$(cd -P "$HOME" && pwd)
  [[ $NODEDIR == "$home"/* ]] ||
    refuse "the log folder .lab/$RUN_NAME is outside the home folder, which Docker on a Mac does not share"
fi

child=""  # what runs in the background now
made=""   # kind may have made containers
up=""     # the cluster is to stay
stop_child() {
  # A signal can arrive after "start" has made the child and before it has written its number down.
  child=${child:-$(jobs -p | tail -n 1)}
  [ -n "$child" ] || return 0
  kill -- "-$child" 2>/dev/null || true
  for _ in $(seq 100); do kill -0 -- "-$child" 2>/dev/null || break; sleep 0.1; done
  kill -9 -- "-$child" 2>/dev/null || true
  wait "$child" 2>/dev/null || true
  child=""
}
# save_node_log: three tries. It is only for reading, and there may be no node at all.
save_node_log() {
  local owner
  for _ in 1 2 3; do
    owner=0
    ours "$NODE" 2>/dev/null || owner=$?
    [ "$owner" -ne 1 ] || return 0
    [ "$owner" -ne 0 ] ||
      ! docker exec "$NODE" journalctl -u kubelet -u minus --no-pager >"$RUN/node.log" 2>&1 || return 0
    sleep 0.2
  done
}
# cleanup STATUS: the one way out, once the lock is ours. It ends the script.
cleanup() {
  local status=$1
  trap '' HUP INT QUIT TERM
  trap '' PIPE; echo >/dev/null # no message may end this, nor one that failed before: see say
  stop_child
  [ -z "$up" ] || exit "$status"
  if [ -n "$made" ]; then
    # What the node says about itself goes with it, so it is saved first.
    save_node_log
    remove_ours || {
      say "up.sh: could not remove the cluster $CLUSTER: run lab/cluster/down.sh $NAME"
      exit 1
    }
    rm -f "${KUBECONFIG:?}"
    say "up.sh: no cluster $CLUSTER of this run is left. Logs are in .lab/$RUN_NAME"
  fi
  rm -f "${LOCK:?}"
  exit "$status"
}

# start COMMAND...: in the background and at the head of its own process group, so that a signal
# reaches this script at once and it can stop the command with all that it started.
start() {
  set -m
  "$@" </dev/null &
  child=$!
  set +m
}
finish() { # waits for what "start" started, and has its exit status
  local status=0
  wait "$child" || status=$?
  child=""
  return "$status"
}
run() {
  start "$@"
  finish
}

trap '' HUP INT QUIT TERM # between taking the lock and setting the traps
mkdir -p "$LAB"
take_lock "$LOCK" || fail "the name $NAME is in use: lab/cluster/down.sh $NAME frees it (or .lab cannot be written)"
echo "$$" >"$LOCK" # down.sh looks whether we still run
trap 'cleanup $?' EXIT
# A signal runs cleanup itself. With "exit" instead, one that arrives as the trap on EXIT starts would
# end that trap, and bash does not run it again. Deaf first, or a second signal would start cleanup anew.
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 129' HUP
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 130' INT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 131' QUIT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 143' TERM

arch=$(docker version --format '{{.Server.Arch}}') || fail "cannot ask Docker for its platform"
found=$(containers) || fail "cannot ask Docker for the cluster $CLUSTER"
[ -z "$found" ] ||
  fail "a cluster $CLUSTER exists already. lab/cluster/down.sh $NAME removes it if this folder made it"

run "$ROOT/lab/fetch.sh" kind
rm -rf "${RUN:?}"
mkdir -p "$NODEDIR/audit"
[ "$files" = "$here" ] || echo "up.sh: the node's files come from CLUSTER_FILES: for tests only"
cp "$files/minus.service" "$files/20-minus.conf" "$files/audit-policy.yaml" "$NODEDIR/"
# Made here, so that they are ours to read: the API server would make its log for root alone.
: >"$NODEDIR/audit/audit.log"
: >"$NODEDIR/minus.log"
printf 'MINUS_RUN=%s\nMINUS_FLAGS=%s\n' "$run_id" "$*" >"$NODEDIR/minus.env"
config=$(<"$files/kind.yaml")
# Assigned first: inside the quotes of a printf, bash 3.2, that of a Mac, keeps inner quotes.
config=${config//@IMAGE@/"$NODE_IMAGE"}
config=${config//@DIR@/"$NODEDIR"}
printf '%s\n' "$config" >"$RUN/kind.yaml"
# For the node's platform, which is linux also on a Mac.
run env CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -C "$ROOT" -o "$NODEDIR/minus" ./cmd/minus

# Several clusters on one Linux kernel run out of these.
# https://kind.sigs.k8s.io/docs/user/known-issues/#pod-errors-due-to-too-many-open-files
limit=/proc/sys/fs/inotify/max_user_instances
if [ -r "$limit" ] && [ "$(cat "$limit")" -lt 512 ]; then
  { sudo -n sysctl -qw fs.inotify.max_user_instances=512 &&
    echo "up.sh: raised fs.inotify.max_user_instances to 512 for the whole machine, and it stays so"; } ||
    echo "up.sh: fs.inotify.max_user_instances is $(cat "$limit") and could not be raised: several clusters may fail" >&2
fi
docker image inspect "$NODE_IMAGE" >/dev/null 2>&1 || run docker pull -q "$NODE_IMAGE"

minus_state() { docker exec "$NODE" systemctl is-failed minus.service 2>/dev/null || true; }
no_minus() {
  echo "up.sh: minus did not start. The end of .lab/$RUN_NAME/node/minus.log:" >&2
  tail -n 5 "$NODEDIR/minus.log" >&2
  exit 1
}
made=1
# --retain: kind must not delete by name after a failure, which could hit a cluster that is not ours.
start env KIND_EXPERIMENTAL_PROVIDER=docker "$KIND" create cluster --name "$CLUSTER" --config "$RUN/kind.yaml" \
  --kubeconfig "$KUBECONFIG" --retain --wait 120s >"$RUN/kind.log" 2>&1
# Without minus the API server never comes up, and kind would wait for minutes.
while kill -0 "$child" 2>/dev/null; do
  [ "$(minus_state)" != failed ] || no_minus
  sleep 1
done
if ! finish; then
  [ "$(minus_state)" != failed ] || no_minus
  echo "up.sh: kind could not make the cluster. The end of .lab/$RUN_NAME/kind.log:" >&2
  tail -n 30 "$RUN/kind.log" >&2
  exit 1
fi

kube() { docker exec "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf "$@"; }
run docker exec "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf \
  wait --for=condition=Ready node --all --timeout=120s >/dev/null || fail "the node is not Ready"
# A Pod needs it, and it is made a little after the node is Ready.
end=$((SECONDS + 60))
until kube get serviceaccount default >/dev/null 2>&1; do
  [ "$SECONDS" -lt "$end" ] || fail "namespace default has no service account after 60s"
  sleep 1
done

# "up" means that a write through the API server was seen by the minus of this run: a name that no
# other run has, in the log that only this minus writes.
map=em1-up-$(openssl rand -hex 6)
kube create configmap "$map" >/dev/null || fail "the API server did not take the write of ConfigMap $map"
others=$(around_minus) || exit 1 # it has said why
[ -z "$others" ] ||
  fail "$(wc -l <<<"$others" | tr -d ' ') connections to etcd are not of minus, so the API server goes around it: $(head -n 1 <<<"$others")"
line="\"op\":\"put\",\"key\":\"/registry/configmaps/default/$map\""
end=$((SECONDS + 30))
until grep -qF -- "$line" "$NODEDIR/minus.jsonl" 2>/dev/null; do
  [ "$SECONDS" -lt "$end" ] ||
    fail "the key of ConfigMap $map is not in the log of minus"
  sleep 1
done
[[ $(head -n 1 "$NODEDIR/minus.jsonl") == *"\"run\":\"$run_id\",\"part\":\"B\""* ]] ||
  fail "the run line of minus.jsonl does not say run $run_id, part B"
# This delete goes through minus too: with minus gone by now it fails, and so does up.sh.
kube delete configmap "$map" >/dev/null || fail "ConfigMap $map could not be deleted"

trap '' HUP INT QUIT TERM # from here on the cluster is the caller's
# Said first: up.sh fails if nobody can read it, and then the cluster must go.
echo "up: cluster $CLUSTER, run $run_id, kubeconfig .lab/$RUN_NAME/kubeconfig, logs .lab/$RUN_NAME/node"
up=1
