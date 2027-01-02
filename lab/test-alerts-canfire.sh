# shellcheck shell=bash
# Does every metric that a loaded rule reads have a series? Sourced by lab/test-alerts-fire.sh, which has T and ask.
#
# It exists because an alert that reads a metric which nobody collects stays quiet for ever, and looks
# like an alert with nothing to say. If it were wrong, "no alert" could come from such a rule.
#
# It sees the name of a metric under its job, and no labels: a rule whose labels match nothing passes.
# So passing does not say that every alert can fire. With one kube-state-metrics two never can:
# KubeStateMetricsShardingMismatch asks how far the shards differ (stdvar), which is 0 for one number,
# and KubeStateMetricsShardsMissing asks whether 2^shards - 1 differs from the sum of 2^ordinal, and
# for one shard both are 1. And without the job "kubelet", KubeletDown does not stay quiet: it fires
# for ever, because the metric of that job is behind "unless".
# shellcheck disable=SC2154 # the variables are those of the scripts that source this

# Metrics that may have no series, and why.
may_lack='
kube_job_labels  kube-state-metrics gives it only when asked to, and its one rule reads it to leave jobs out
kube_state_metrics_list_total  a list is counted when kube-state-metrics asks for one, which it does when a watch that brings the list fails: the test raises its alert with such a plant
'

# canfire NAME: every metric that the expression of a loaded rule reads has a series now, under the job
# that the expression names. It prints a line for each that has none. Prometheus' own parser finds the
# metrics: /api/v1/parse_query.
canfire() {
  local name=$1 rule rule_name selector
  ask "$name" "$T/$name.loaded" /api/v1/rules
  : >"$T/$name.reads"
  while IFS= read -r rule; do
    rule_name=$(jq -r .name <<<"$rule")
    ask "$name" "$T/$name.parsed" /api/v1/parse_query --data-urlencode "query=$(jq -r .query <<<"$rule")"
    jq -r --arg rule "$rule_name" '.data | .. | objects |
      select(.type? == "vectorSelector" or .type? == "matrixSelector") |
      ([.matchers[] | select(.name == "job" and .type == "=") | .value] | first) as $job |
      "\($rule) \(.name)\(if $job then "{job=\"\($job)\"}" else "" end)"' "$T/$name.parsed" >>"$T/$name.reads" ||
      bad "cannot read what $rule_name reads"
  done < <(jq -c '.data.groups[].rules[] | {name, query}' "$T/$name.loaded")
  [ -s "$T/$name.reads" ] || bad "no rule reads anything: are rules loaded?"
  while IFS= read -r selector; do
    ! grep -qE "^${selector%%\{*} " <<<"$may_lack" || continue
    ask "$name" "$T/$name.count" /api/v1/query --data-urlencode "query=count($selector)"
    jq -e '.data.result | length > 0' "$T/$name.count" >/dev/null && continue
    awk -v sel="$selector" '$2 == sel { print $1 " reads " sel ", which has no series" }' "$T/$name.reads" | sort -u
  done < <(cut -d' ' -f2 "$T/$name.reads" | sort -u)
}
