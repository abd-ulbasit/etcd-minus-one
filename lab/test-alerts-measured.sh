# shellcheck shell=bash
# What has to hold before anybody may say that no alert fired: the checks that the client has to make,
# asked of a real Prometheus in the same way. Sourced by the real tests, which have T, bad, node and
# now.
#
# It exists so that the real test can show, for each planted mistake, that it would be seen. If it were
# wrong, a run without data could read as a run without alerts.
# shellcheck disable=SC2154 # the variables are those of the scripts that source this

# Of the rules that alert and of those that record.
want_names=$(sed -n 's/^ *- alert: //p; s/^[ -]*record: //p' "$ROOT/lab/cluster/rules.yaml" | jq -R . | jq -sc sort)

# ask NAME FILE PATH [curl arguments...]: one answer of the Prometheus of cluster NAME, asked from its
# node. A question that fails ends the try: it never reads as an answer with nothing in it.
ask() {
  local name=$1 file=$2 path=$3
  shift 3
  node "$name" curl -fsS --max-time 10 -G "http://em1-$name-prometheus:9090$path" "$@" >"$file" ||
    bad "the question $path $* failed"
  [ "$path" = /metrics ] || jq -e '.status == "success"' "$file" >/dev/null || bad "the question $path $* failed: $(cat "$file")"
}
range() { ask "$1" "$2" /api/v1/query --data-urlencode "query=$3[$4s]"; } # NAME FILE SERIES SECONDS

# mark NAME: a time from which on to measure. It saves Prometheus' own counters, and prints the time.
mark() { ask "$1" "$T/$1.before" /metrics; now; }

# times FILE FILTER: when the samples were taken, of the series that the jq filter lets through.
times() { jq -c "[.data.result[] | select($2) | .values[][0]] | sort" "$1"; }

# covers WHAT TIMES FROM TO: a line for each way in which the samples do not cover the time.
covers() {
  jq -rn --arg what "$1" --argjson t "$2" --argjson from "$3" --argjson to "$4" '
    if ($t | length) == 0 then "no sample of \($what)" else
      ($t[0] - $from | select(. > 45) | "the first sample of \($what) is \(floor)s after the start"),
      ($to - $t[-1] | select(. > 45) | "the last sample of \($what) is \(floor)s before the end"),
      ([range(1; $t | length) as $i | $t[$i] - $t[$i - 1]] | max // 0 | select(. > 45) |
        "a gap of \(floor)s between samples of \($what)")
    end' || bad "cannot read the samples of $1"
}

# counter FILE NAME: the sum over all groups of rules. Nothing if there is no such counter.
counter() { awk -v name="$2{" 'index($0, name) == 1 { sum += $NF; seen = 1 } END { if (seen) print sum }' "$1"; }

# problems NAME FROM: every reason why the time since FROM is not measured, one a line.
problems() {
  local name=$1 from=$2 to seconds got before now_
  to=$(now) seconds=$(($(now) - from + 1))
  range "$name" "$T/$name.keep" "kube_pod_created{job=\"kube-state-metrics\",namespace=\"default\",pod=\"keep\",uid=\"$(cat "$T/$name.uid")\"}" "$seconds"
  range "$name" "$T/$name.alerts" ALERTS "$seconds"
  range "$name" "$T/$name.lease" 'kube_lease_renew_time{namespace="kube-node-lease"}' "$seconds"
  range "$name" "$T/$name.up" up "$seconds"
  ask "$name" "$T/$name.rules" /api/v1/rules
  ask "$name" "$T/$name.metrics" /metrics

  covers keep "$(times "$T/$name.keep" true)" "$from" "$to"
  covers "our rule" "$(times "$T/$name.alerts" '.metric.alertname == "EtcdMinusOneKeepExists" and .metric.alertstate == "firing"')" "$from" "$to"
  covers "the Lease" "$(times "$T/$name.lease" true)" "$from" "$to"
  # A target that is never read gives no alert and no error, so that each has to be seen.
  for got in kube-state-metrics:8080 kube-state-metrics:8081 kubelet:10250; do
    covers "up of $got" "$(jq -c --arg job "${got%:*}" --arg port ":${got#*:}" '[.data.result[] |
      select(.metric.job == $job and (.metric.instance | endswith($port))) |
      .values[] | select(.[1] == "1") | .[0]] | sort' "$T/$name.up")" "$from" "$to"
  done
  # The node renews its Lease every 10 s. An old time means that kube-state-metrics no longer hears the
  # API server, and gives its old objects.
  jq -r '[.data.result[].values[] | .[0] - (.[1] | tonumber)] | max // 0 | select(. > 60) |
    "the Lease of the node stands still: \(floor)s old"' "$T/$name.lease" || bad "cannot read the samples of the Lease"

  jq -r --argjson want "$want_names" '
    ([.data.groups[].rules[].name] | sort) as $got |
    (select($got != $want) | "rules loaded: \($got | length), want \($want | length)"),
    (.data.groups[] | select(.interval != 30) | "group \(.name) is evaluated every \(.interval)s"),
    ([.data.groups[].rules[] | select(.health != "ok") | .name] | select(length > 0) |
      "rules that are not ok: \(join(" "))")' "$T/$name.rules" || bad "cannot read the rules"

  for got in prometheus_rule_evaluation_failures_total:failed prometheus_rule_group_iterations_missed_total:"were missed"; do
    before=$(counter "$T/$name.before" "${got%%:*}") now_=$(counter "$T/$name.metrics" "${got%%:*}")
    if [ -z "$now_" ]; then echo "no counter ${got%%:*}"
    elif [ "$now_" != "${before:-0}" ]; then echo "evaluations ${got#*:}: ${before:-0} before, $now_ now"
    fi
  done
}

# says NAME FROM TEXT: the time since FROM is not measured, and TEXT is one reason.
says() { ! measured "$1" "$2" >"$T/found" && grep -qE -- "$3" "$T/found"; }

# measured NAME FROM: fails, and says why, unless the time since FROM is measured.
measured() {
  local found
  found=$(problems "$1" "$2") || exit 1
  [ -z "$found" ] || { echo "$found"; return 1; }
}
