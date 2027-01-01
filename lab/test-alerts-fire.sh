# shellcheck shell=bash
# The part of lab/test-alerts.sh that shows that the loaded alerts can fire. Sourced by it, which has T,
# bad and caught. It is in no workflow, like the other test with clusters.
#
# It exists because the other test shows only that data arrives. If this one were wrong, an alert that
# nobody can ever raise could be counted as one that had nothing to say.
# shellcheck disable=SC2154 # the variables are those of lab/test-alerts.sh

up=$ROOT/lab/cluster/up.sh down=$ROOT/lab/cluster/down.sh alerts=$ROOT/lab/cluster/alerts.sh
finish() {
  "$alerts" stop ta-c || true
  "$down" ta-c >/dev/null 2>&1 || true
}
trap finish EXIT
trap 'exit 130' HUP INT QUIT TERM
# shellcheck source=lab/test-alerts-cluster.sh
source "$ROOT/lab/test-alerts-cluster.sh"
# shellcheck source=lab/test-alerts-canfire.sh
source "$ROOT/lab/test-alerts-canfire.sh"

# The planted files. "fast": the real ones, but no alert waits, and one threshold is within reach.
mkdir -p "$T/fast" "$T/lacking" "$T/oneport"
for f in fast lacking oneport; do cp "$ROOT"/lab/cluster/{rules.yaml,prometheus.yml,users.yaml} "$T/$f/"; done
sed 's/^\( *for:\) .*/\1 0s/; s/) > 0\.95$/) > 0.001/' "$ROOT/lab/cluster/rules.yaml" >"$T/fast/rules.yaml"
[ "$(diff "$ROOT/lab/cluster/rules.yaml" "$T/fast/rules.yaml" | grep -c '^> .*) > 0\.001$')" = 1 ] || bad "the threshold was not planted"
# "lacking": no ResourceQuotas for kube-state-metrics, no recording rules, no job "kubelet".
sed 's/, resourcequotas\]/]/' "$ROOT/lab/cluster/users.yaml" >"$T/lacking/users.yaml"
awk '/^- name: / { skip = ($3 == "k8s.rules.container_resource") } !skip' "$T/fast/rules.yaml" >"$T/lacking/rules.yaml"
awk '/^- job_name: kubelet$/ { exit } 1' "$ROOT/lab/cluster/prometheus.yml" >"$T/lacking/prometheus.yml"
# "oneport": without the second port of kube-state-metrics.
sed 's/, "@KSM@:8081"//' "$ROOT/lab/cluster/prometheus.yml" >"$T/oneport/prometheus.yml"
for f in lacking/users.yaml lacking/rules.yaml lacking/prometheus.yml oneport/prometheus.yml; do
  ! cmp -s "$T/$f" "$ROOT/lab/cluster/${f#*/}" || bad "the plant $f changed nothing"
done

"$up" ta-c >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "up of ta-c failed"; }
pause=$(node ta-c crictl images | awk '/pause/ { print $1 ":" $2; exit }')
[ -n "$pause" ] || bad "the node has no pause image"
CLUSTER_FILES=$T/fast "$alerts" start ta-c >/dev/null
kube ta-c run keep "--image=$pause" --image-pull-policy=Never >/dev/null

# One of each thing that a rule is about: the cluster of a run has no ResourceQuota, Job and so on, and
# without one there is no series. The Pod with a gate is the one with a "status reason".
kube ta-c taint node em1-ta-c-control-plane em1-test=x:PreferNoSchedule >/dev/null
sed "s|@PAUSE@|$pause|" <<'END' | docker exec -i em1-ta-c-control-plane kubectl --kubeconfig /etc/kubernetes/admin.conf apply -f - >/dev/null
apiVersion: v1
kind: Namespace
metadata: {name: em1-quota}
---
apiVersion: v1
kind: ResourceQuota
metadata: {name: one-pod, namespace: em1-quota}
spec: {hard: {pods: "1"}}
---
apiVersion: v1
kind: PersistentVolume
metadata: {name: em1-volume}
spec: {capacity: {storage: 1Mi}, accessModes: [ReadWriteOnce], hostPath: {path: /tmp/em1-volume}}
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: em1-set}
spec:
  serviceName: em1-set
  selector: {matchLabels: {app: em1-set}}
  template:
    metadata: {labels: {app: em1-set}}
    spec: {containers: [{name: c, image: "@PAUSE@", imagePullPolicy: Never}]}
---
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata: {name: em1-budget}
spec: {minAvailable: 1, selector: {matchLabels: {app: em1-set}}}
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata: {name: em1-scaler}
spec: {scaleTargetRef: {apiVersion: apps/v1, kind: StatefulSet, name: em1-set}, minReplicas: 1, maxReplicas: 2}
---
apiVersion: batch/v1
kind: Job
metadata: {name: em1-job}
spec:
  activeDeadlineSeconds: 5
  backoffLimit: 0
  template:
    spec: {restartPolicy: Never, containers: [{name: c, image: "@PAUSE@", imagePullPolicy: Never}]}
---
apiVersion: v1
kind: Pod
metadata: {name: em1-waiting}
spec: {containers: [{name: c, image: "em1.invalid/none:1", imagePullPolicy: Never}]}
---
apiVersion: v1
kind: Pod
metadata: {name: em1-gated}
spec: {schedulingGates: [{name: em1.invalid/gate}], containers: [{name: c, image: "@PAUSE@", imagePullPolicy: Never}]}
---
apiVersion: v1
kind: Pod
metadata: {name: em1-too-big}
spec:
  containers:
  - {name: c, image: "@PAUSE@", imagePullPolicy: Never, resources: {requests: {cpu: "1000", memory: 1000Gi}}}
END
# A new namespace has its service account a moment later.
wait_for 60 "a Pod in the namespace with a quota" kube ta-c -n em1-quota run one "--image=$pause" --image-pull-policy=Never

all_can() { local found; found=$(canfire ta-c) && [ -z "$found" ] || { echo "$found"; return 1; }; }
wait_for 300 "every loaded rule to be able to fire" all_can
echo "every loaded rule can fire: $(cut -d' ' -f1 "$T/ta-c.reads" | sort -u | wc -l | tr -d ' ') rules," \
  "$(cut -d' ' -f2 "$T/ta-c.reads" | sort -u | wc -l | tr -d ' ') things that they read"

firing() { # ALERT
  ask ta-c "$T/firing" /api/v1/query --data-urlencode "query=ALERTS{alertname=\"$1\",alertstate=\"firing\"}"
  jq -e '.data.result | length > 0' "$T/firing" >/dev/null
}
for alert in KubeQuotaFullyUsed KubeCPUOvercommit KubeMemoryOvercommit KubeletTooManyPods; do
  wait_for 200 "$alert" firing "$alert"
  echo "fires when it should: $alert"
done
for alert in KubeletDown KubeStateMetricsListErrors KubeStateMetricsWatchErrors; do
  ! firing "$alert" || bad "$alert fires although nothing is wrong"
done

# Two ports of kube-state-metrics under one job: each thing still comes once.
ask ta-c "$T/once" /api/v1/query --data-urlencode 'query=count(kube_pod_created{pod="keep"})'
[ "$(jq -r '.data.result[0].value[1]' "$T/once")" = 1 ] || bad "keep does not come once: $(cat "$T/once")"
ask ta-c "$T/twice" /api/v1/query --data-urlencode \
  'query=count by (__name__) (count by (__name__, instance) ({job="kube-state-metrics"})) > 1'
twice=$(jq -r '[.data.result[].metric.__name__] | sort | join(" ")' "$T/twice")
! grep -vE '^(up|scrape_[a-z_]+)$' <<<"$(tr ' ' '\n' <<<"$twice")" || bad "both ports of kube-state-metrics give these"
echo "given by both ports: $twice, which Prometheus adds to every target"

# What each group needs is taken away.
cannot() { # TEXT: the check fails and one of its lines says TEXT
  local found
  found=$(canfire ta-c)
  grep -E -- "$1" <<<"$found" || return 0
  return 1
}
says_all() { # TEXT...: the lines of the check have each of these
  local found text
  found=$(canfire ta-c)
  for text in "$@"; do grep -qE -- "$text" <<<"$found" || { echo "$found"; return 1; }; done
  # and nothing that the plant did not cause
  ! grep -vE "$allowed" <<<"$found"
}
restart_alerts ta-c "$T/lacking"
allowed='kube_resourcequota|namespace_(cpu|memory):|kubelet'
wait_for 300 "the check to name what is lacking" says_all 'KubeQuotaExceeded cannot fire: kube_resourcequota' \
  'KubeCPUOvercommit cannot fire: namespace_cpu:' 'KubeMemoryOvercommit cannot fire: namespace_memory:' \
  'KubeletDown cannot fire: up[{]job="kubelet"[}]' 'KubeletTooManyPods cannot fire: kubelet_running_pods'
caught "KubeQuotaExceeded cannot fire" cannot 'KubeQuotaExceeded cannot fire'
caught "KubeCPUOvercommit cannot fire" cannot 'KubeCPUOvercommit cannot fire'
caught "KubeletTooManyPods cannot fire" cannot 'KubeletTooManyPods cannot fire'
for alert in KubeletDown KubeStateMetricsListErrors; do
  wait_for 240 "$alert" firing "$alert"
  echo "fires when it should: $alert"
done
restart_alerts ta-c "$T/oneport"
allowed='kube_state_metrics_'
wait_for 240 "the check to name the second port" says_all 'KubeStateMetricsWatchErrors cannot fire: kube_state_metrics_watch_total'
caught "KubeStateMetricsWatchErrors cannot fire" cannot 'KubeStateMetricsWatchErrors cannot fire'
"$alerts" stop ta-c
"$down" ta-c >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "down.sh of ta-c failed"; }
