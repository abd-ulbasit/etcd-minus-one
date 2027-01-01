#!/usr/bin/env bash
# Check that lab/cluster/render-rules.sh check fails when it must. Usage: lab/test-rules.sh
# "make baseline" runs it. It downloads the chart and Helm, as the script does.
#
# It exists because that check is what keeps the committed rules the pinned ones. If it were wrong, an
# edited threshold or a lost alert could pass.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
T=$LAB/test-rules
chart=$(sed -n 's/^ *chart=//p' "$ROOT/lab/fetch.sh")
"$ROOT/lab/fetch.sh" rules
"$ROOT/lab/fetch.sh" helm

# caught TEXT COMMAND...: the command fails and says TEXT.
caught() {
  local text=$1
  shift
  if "$@" >"$T/out" 2>&1; then cat "$T/out" >&2; echo "lab/test-rules.sh: the planted mistake was not caught: $text" >&2; exit 1; fi
  grep -qE -- "$text" "$T/out" || { cat "$T/out" >&2; echo "lab/test-rules.sh: it fails, but does not say: $text" >&2; exit 1; }
  echo "plant caught: $(grep -E -- "$text" "$T/out" | head -n 1 | sed "s|$ROOT/||g")"
}
# copy: a copy of lab/ with a chart of its own to change.
copy() {
  rm -rf "$T/tree" && mkdir -p "$T/tree/.lab"
  cp -R "$ROOT/lab" "$T/tree/lab"
  cp -R "$LAB/$chart" "$T/tree/.lab/$chart"
  cp -R "$(dirname "$HELM")" "$T/tree/.lab/"
}
# changed FILE: the plant did change it.
changed() { ! cmp -s "$T/tree/.lab/$chart/$1" "$LAB/$chart/$1" || { echo "lab/test-rules.sh: the plant changed nothing in $1" >&2; exit 1; }; }

rm -rf "$T" && mkdir -p "$T"
sed 's/for: 1h$/for: 2h/' "$ROOT/lab/cluster/rules.yaml" >"$T/rules.planted"
caught "^\+    for: 1h" "$ROOT/lab/cluster/render-rules.sh" check "$T/rules.planted"

storage=templates/prometheus/rules-1.14/kubernetes-storage.yaml
copy
awk '/- alert: KubePersistentVolumeErrors/ { print "    - alert: EtcdMinusOnePlanted\n      expr: up{job=\"kube-state-metrics\"} == 0" } 1' \
  "$LAB/$chart/$storage" >"$T/tree/.lab/$chart/$storage"
changed "$storage"
caught "^> EtcdMinusOnePlanted" "$T/tree/lab/cluster/render-rules.sh" check

copy
# One that is not loaded, so that only the list of names can see that it is gone.
sed 's/^  disabled: {}$/  disabled: {KubeQuotaExceeded: true}/' "$LAB/$chart/values.yaml" >"$T/tree/.lab/$chart/values.yaml"
changed values.yaml
caught "^< KubeQuotaExceeded" "$T/tree/lab/cluster/render-rules.sh" check
copy
# The script itself without one recording rule that an alert reads.
sed '/^namespace_memory:kube_pod_container_resource_requests:sum$/d' "$ROOT/lab/cluster/render-rules.sh" \
  >"$T/tree/lab/cluster/render-rules.sh"
! cmp -s "$ROOT/lab/cluster/render-rules.sh" "$T/tree/lab/cluster/render-rules.sh" || { echo "lab/test-rules.sh: the plant changed nothing" >&2; exit 1; }
caught "reads namespace_memory:.* which no loaded rule records" "$T/tree/lab/cluster/render-rules.sh" check
echo "lab/test-rules.sh passed"
