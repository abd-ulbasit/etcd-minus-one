#!/usr/bin/env bash
# Run kube-state-metrics and Prometheus beside the node of one cluster of lab/cluster/up.sh.
# Usage: lab/cluster/alerts.sh start NAME  after up.sh NAME. It returns once there is data.
#        lab/cluster/alerts.sh stop NAME   before down.sh NAME
# Both listen on the network of kind only, under the names em1-NAME-ksm and em1-NAME-prometheus: ask
# from the node, http://em1-NAME-prometheus:9090. Their files and, after stop, their logs are in
# .lab/cluster-NAME/alerts. CLUSTER_FILES names another folder for prometheus.yml, rules.yaml and
# users.yaml, which only lab/test-alerts*.sh do, to plant mistakes.
#
# It exists so that a run can say which alerts fired. If it were wrong, Prometheus could watch another
# cluster or load no rule, and "no alert" would be read from nothing.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
case "${1:-}:$#" in
  start:2 | stop:2) ;;
  *) echo "usage: lab/cluster/alerts.sh start NAME | stop NAME" >&2; exit 2 ;;
esac
verb=$1
# shellcheck source=lab/cluster/common.sh
source "$here/common.sh" "$2"
fail() { echo "alerts.sh: $1" >&2; exit 1; }

KSM_IMAGE=registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.21.0@sha256:f087de8d12aa88c73469aaec9e72371c299bab95ee662144ba7a31ce848b0b47
PROM_IMAGE=quay.io/prometheus/prometheus:v3.17.0@sha256:6f3b8b7ead4fb2d146b89503b5d244ee51dfa58316badee0fabbbca78c141438
ksm=$CLUSTER-ksm prom=$CLUSTER-prometheus
dir=$(cd -P "$ROOT" && pwd)/.lab/$RUN_NAME/alerts
lock=$LAB/$RUN_NAME.alerts.lock # a cluster's name has no dot, so no other cluster has this file

if [ "$verb" = start ]; then
  [ "$(whose "$NODE" 2>/dev/null)" = ours ] ||
    fail "there is no cluster $CLUSTER of this folder: lab/cluster/up.sh $NAME makes it"
fi

# From here "containers", "ours" and "remove_ours" of common.sh mean the two containers of this script
# and not the node: they have a label of their own, which down.sh does not look for, and both mount the
# folder config/ of this run at /em1, which is how "ours" knows them.
# shellcheck disable=SC2329 # common.sh calls it
containers() { docker ps -aq --filter "label=em1.alerts=$CLUSTER"; }
NODEDIR=$dir/config

if [ "$verb" = stop ]; then
  trap '' HUP INT QUIT TERM # half a removal would leave a container with a key
  trap '' PIPE              # and a message that nobody can read must not end it
  pid=$(cat "$lock" 2>/dev/null || true)
  if [ -n "$pid" ]; then
    line=$(command_of "$pid") || fail "no answer from ps about process $pid, which may be alerts.sh start $NAME"
    [[ "$line " != *"alerts.sh start $NAME "* ]] || fail "alerts.sh start $NAME still runs (process $pid): stop it first"
  fi
  found=$(ask containers) || fail "cannot ask Docker for the containers of $CLUSTER"
  other=""
  for id in $found; do
    [ "$(ask whose "$id")" = ours ] || other=$id
  done
  for name in "$ksm" "$prom"; do # what they said is only for reading
    [ "$(whose "$name" 2>/dev/null)" != ours ] || docker logs "$name" >"$dir/${name##*-}.log" 2>&1 || true
  done
  remove_ours || fail "could not remove the containers of $CLUSTER: try again"
  rm -rf "$dir/kubeconfig" "$dir/kubelet" "$lock"
  [ -z "$other" ] || fail "a container with the label of $CLUSTER is there that this folder did not make: left alone"
  echo "alerts: none of $CLUSTER is left" || true # all is gone, also if nobody reads this
  exit 0
fi

files=${CLUSTER_FILES:-$here}
done_=""
# run COMMAND...: in a process group of its own, as in up.sh, so that a signal reaches this script at
# once and it can stop the command with all that it started. A first "docker pull" takes long.
child=""
run() {
  local status=0
  set -m
  "$@" </dev/null &
  child=$!
  set +m
  wait "$child" || status=$?
  child=""
  return "$status"
}
stop_child() {
  child=${child:-$(jobs -p | tail -n 1)} # the signal may arrive before "run" has written the number down
  [ -n "$child" ] || return 0
  kill -- "-$child" 2>/dev/null || true
  for _ in $(seq 100); do kill -0 -- "-$child" 2>/dev/null || break; sleep 0.1; done
  kill -9 -- "-$child" 2>/dev/null || true
  wait "$child" 2>/dev/null || true
}
# cleanup STATUS: the one way out of a start that did not finish.
cleanup() {
  trap '' HUP INT QUIT TERM
  trap '' PIPE; echo >/dev/null # no message may end this, nor one that failed before: see say
  stop_child
  [ -z "$done_" ] || exit "$1"
  remove_ours || { say "alerts.sh: run lab/cluster/alerts.sh stop $NAME: containers may be left"; exit 1; }
  rm -rf "$dir/kubeconfig" "$dir/kubelet" "$lock"
  exit "$1"
}
trap '' HUP INT QUIT TERM # between taking the lock and setting the traps
mkdir -p "$LAB"
take_lock "$lock" || fail "the name $NAME is in use: lab/cluster/alerts.sh stop $NAME frees it"
echo "$$" >"$lock"
trap 'cleanup $?' EXIT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 129' HUP
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 130' INT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 131' QUIT
trap 'trap "" HUP INT QUIT TERM; trap - EXIT; cleanup 143' TERM

found=$(containers) || fail "cannot ask Docker for the containers of $CLUSTER"
if [ -n "$found" ]; then
  done_=1 # they are not of this call, so they stay
  rm -f "$lock"
  fail "containers of $CLUSTER exist already: lab/cluster/alerts.sh stop $NAME removes those of this folder"
fi
for image in "$KSM_IMAGE" "$PROM_IMAGE"; do
  docker image inspect "$image" >/dev/null 2>&1 || run docker pull -q "$image"
done
rm -rf "${dir:?}"
# The key is for its owner alone. Prometheus runs as another user and must read config/.
(umask 077 && mkdir -p "$dir/config")
sed "s/@KSM@/$ksm/g; s/@NODE@/$NODE/g" "$files/prometheus.yml" >"$dir/config/prometheus.yml"
cp "$files/rules.yaml" "$dir/config/"
chmod 755 "$dir/config"
chmod 644 "$dir/config/prometheus.yml" "$dir/config/rules.yaml"

# Both programs get a user of their own, with the rights in users.yaml: certificates of the cluster,
# made in the node as kubeadm describes it. The names tell their requests from others.
# https://kubernetes.io/docs/tasks/administer-cluster/kubeadm/kubeadm-certs/#kubeconfig-additional-users
# It prints the kubeconfig of kube-state-metrics, or, for "kubelet", certificate and key in one file.
# shellcheck disable=SC2016 # the shell in the node expands it
make_user='set -eu
export KUBECONFIG=/etc/kubernetes/admin.conf
printf "%s\n" "$1" | kubectl apply -f - >/dev/null
work=$(mktemp -d)
kubectl -n kube-system get configmap kubeadm-config -o "jsonpath={.data.ClusterConfiguration}" >"$work/config"
name=kube-state-metrics
[ "$2" != kubelet ] || name=em1-prometheus-kubelet
kubeadm kubeconfig user --client-name "$name" --config "$work/config" >"$work/user"
if [ "$2" = kubelet ]; then
  for field in client-certificate-data client-key-data; do
    kubectl --kubeconfig "$work/user" config view --raw -o "jsonpath={.users[0].user.$field}" | base64 -d
  done
else
  cat "$work/user"
fi
rm -r "$work"'
users=$(cat "$files/users.yaml")
(umask 077 && : >"$dir/kubeconfig") # it keeps these rights when it is written to
run docker exec "$NODE" sh -c "$make_user" _ "$users" kube-state-metrics >"$dir/kubeconfig"
# Prometheus runs as another user: it can read its key, and on this machine nobody else can reach it,
# because the folder above is its owner's alone.
mkdir "$dir/kubelet"
run docker exec "$NODE" sh -c "$make_user" _ "$users" kubelet >"$dir/kubelet/kubelet.pem"
chmod 755 "$dir/kubelet"
chmod 644 "$dir/kubelet/kubelet.pem"

# No restart policy: one that dies stays dead, and the samples show the gap.
run docker run -d --name "$ksm" --label "em1.alerts=$CLUSTER" --network kind --user "$(id -u):$(id -g)" \
  -v "$NODEDIR:/em1:ro" -v "$dir/kubeconfig:/kubeconfig:ro" "$KSM_IMAGE" --kubeconfig=/kubeconfig \
  --resources=pods,nodes,persistentvolumes,deployments,statefulsets,daemonsets,jobs,horizontalpodautoscalers,poddisruptionbudgets,leases,resourcequotas >/dev/null
run docker run -d --name "$prom" --label "em1.alerts=$CLUSTER" --network kind -v "$NODEDIR:/em1:ro" \
  -v "$dir/kubelet:/kubelet:ro" "$PROM_IMAGE" --config.file=/em1/prometheus.yml --storage.tsdb.path=/prometheus >/dev/null

# query PROMQL: asked from the node, as the client does.
query() { docker exec "$NODE" curl -fsS --max-time 10 -G "http://$prom:9090/api/v1/query" --data-urlencode "query=$1"; }
# Done means that Prometheus has data about Pods, under whatever job: the job is for the client to judge.
end=$((SECONDS + ${ALERTS_SECONDS:-180}))
until [[ $(query kube_pod_created 2>/dev/null) == *'"result":[{'* ]]; do
  for name in "$ksm" "$prom"; do
    [ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] && [ "$SECONDS" -lt "$end" ] && continue
    docker logs --tail 5 "$name" >&2 || true
    fail "no data about Pods in Prometheus. The last lines of $name are above"
  done
  sleep 1
done

trap '' HUP INT QUIT TERM # from here on they are the caller's
# Said first: start fails if nobody can read it, and then the containers must go.
echo "alerts: $prom has data, ask http://$prom:9090 from the node"
done_=1
