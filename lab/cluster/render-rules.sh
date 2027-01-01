#!/usr/bin/env bash
# Make lab/cluster/rules.yaml, the alert rules that the Prometheus of a cluster loads.
# Usage: lab/cluster/render-rules.sh               write it
#        lab/cluster/render-rules.sh check [FILE]  fail if FILE, or rules.yaml, is not what would be written
#
# It exists because the chart's rules are a Helm template, which Prometheus cannot read. The result is
# committed, so nobody needs Helm to use it. If it were wrong, or edited by hand, the table would say
# who noticed a break by rules that are not the pinned ones.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/../env.sh"
rules=$ROOT/lab/cluster/rules.yaml
case "$#:${1:-}" in
  0:) ;;
  1:check | 2:check) ;;
  *) echo "usage: lab/cluster/render-rules.sh [check [FILE]]" >&2; exit 2 ;;
esac
fail() { echo "render-rules.sh: $1" >&2; exit 1; }

# Every alert of the chart that asks kube-state-metrics for job="kube-state-metrics": all are loaded.
# A chart with another set fails, so that none comes or goes unseen. Some need more than the usual
# from alerts.sh, which gives it: see the groups below.
alerts='
KubePodCrashLooping KubePodNotReady KubeDeploymentGenerationMismatch KubeDeploymentReplicasMismatch
KubeDeploymentRolloutStuck KubeStatefulSetReplicasMismatch KubeStatefulSetGenerationMismatch
KubeStatefulSetUpdateNotRolledOut KubeDaemonSetRolloutStuck KubeContainerWaiting
KubeDaemonSetNotScheduled KubeDaemonSetMisScheduled KubeJobNotCompleted KubeJobFailed
KubeHpaReplicasMismatch KubeHpaMaxedOut KubePdbNotEnoughHealthyPods
KubeNodeNotReady KubeNodeUnreachable KubeNodePressure KubeNodeReadinessFlapping KubePersistentVolumeErrors

KubeCPUQuotaOvercommit KubeMemoryQuotaOvercommit KubeQuotaAlmostFull KubeQuotaFullyUsed KubeQuotaExceeded
KubeCPUOvercommit KubeMemoryOvercommit
KubeStateMetricsListErrors KubeStateMetricsWatchErrors KubeStateMetricsShardingMismatch KubeStateMetricsShardsMissing
KubeletDown KubeletTooManyPods
'
# The five about quotas need ResourceQuotas in --resources. The two about overcommit read these two
# recording rules of the chart. The four about kube-state-metrics need its second port. The last two
# need the job "kubelet".
records='
namespace_cpu:kube_pod_container_resource_requests:sum
namespace_memory:kube_pod_container_resource_requests:sum
'
loaded=$(tr '\n' ' ' <<<"$alerts $records")
named=$(tr ' ' '\n' <<<"$alerts" | sed '/^$/d' | LC_ALL=C sort)

"$ROOT/lab/fetch.sh" rules >&2
"$ROOT/lab/fetch.sh" helm >&2
chart=$LAB/$(sed -n 's/^ *chart=//p' "$ROOT/lab/fetch.sh")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
"$HELM" template em1 "$chart" --kube-version "$K8S_VERSION" >"$tmp/chart.yaml" || fail "helm could not render $chart"

# The wrappers of the chart are Kubernetes objects. Prometheus reads groups of rules: each loaded rule
# goes under the name of its group, two spaces further left. "selecting" gets the name of every alert
# that asks for the job, loaded or not. "read" gets the recorded names that a loaded rule asks for, and
# "recorded" those that a loaded rule records: a recorded name is one with a colon in it.
: >"$tmp/selecting" && : >"$tmp/read" && : >"$tmp/recorded"
awk -v loaded="$loaded" -v dir="$tmp" '
  function end_rule(   e) {
    if (kind == "alert" && expr ~ /job="kube-state-metrics"/) print name >(dir "/selecting")
    if (name in want) {
      if (group != last) { printf "- name: %s\n  rules:\n", group; last = group }
      printf "%s", block
      if (kind == "record") print name >(dir "/recorded")
      e = expr
      gsub(/"[^"]*"/, "", e) # a colon in quotes is not part of a name
      while (match(e, /[a-zA-Z_][a-zA-Z0-9_]*(:[a-zA-Z0-9_]+)+/)) {
        print substr(e, RSTART, RLENGTH) >(dir "/read")
        e = substr(e, RSTART + RLENGTH)
      }
    }
    kind = name = block = expr = ""; in_expr = 0
  }
  BEGIN { split(loaded, list, " "); for (i in list) want[list[i]] = 1 }
  /^[^ ]/ { end_rule() }
  /^  - name: / { end_rule(); group = $3 }
  /^    - / { end_rule(); in_rule = 1 }
  /^  - name: |^[^ ]/ { in_rule = 0 }
  in_rule && NF {
    block = block substr($0, 3) "\n"
    if ($0 ~ /^    [- ] (alert|record): /) { kind = substr($(NF - 1), 1, length($(NF - 1)) - 1); name = $NF }
    if ($0 ~ /^    [- ] expr:/) in_expr = 1; else if ($0 ~ /^    [- ] [a-z_]+:/) in_expr = 0
    if (in_expr && $1 !~ /^#/) expr = expr " " $0
  }
  END { end_rule() }
' "$tmp/chart.yaml" >"$tmp/groups.yaml"

diff <(echo "$named") <(LC_ALL=C sort "$tmp/selecting") >"$tmp/diff" || {
  cat "$tmp/diff" >&2
  fail "the alerts of ${chart##*/} that ask for kube-state-metrics are not the ones named in this script (< named, > chart)"
}
unrecorded=$(LC_ALL=C comm -23 <(LC_ALL=C sort -u "$tmp/read") <(LC_ALL=C sort -u "$tmp/recorded"))
[ -z "$unrecorded" ] || fail "a loaded rule reads $(tr '\n' ' ' <<<"$unrecorded"), which no loaded rule records"
{
  cat <<END
# Made by lab/cluster/render-rules.sh: do not edit. All groups but the last are from
# ${chart##*/} (Apache 2.0, https://github.com/prometheus-community/helm-charts).
# The group em1 is ours.
groups:
END
  cat "$tmp/groups.yaml"
  # Ours, with no waiting time: true while the Pod keep exists. Without it in ALERTS, no rule was
  # loaded or the job has another name. No table counts it.
  cat <<'END'
- name: em1
  rules:
  - alert: EtcdMinusOneKeepExists
    expr: kube_pod_created{job="kube-state-metrics", namespace="default", pod="keep"}
END
} >"$tmp/rules.yaml"

if [ "${1:-}" = check ]; then
  diff -u "${2:-$rules}" "$tmp/rules.yaml" || fail "${2:-lab/cluster/rules.yaml} is not what the chart renders to"
  echo "lab/cluster/rules.yaml is what the chart renders to"
else
  cp "$tmp/rules.yaml" "$rules"
  echo "wrote lab/cluster/rules.yaml"
fi
