#!/usr/bin/env bash
# The fixed list of kubectl requests behind contract/requests.txt. Run it through lab/run.sh all.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
k() { "$BIN/kubectl" --request-timeout=30s "$@" >>"$RUN/workload.log" 2>&1; }

# wait_in FILE TEXT: wait until TEXT shows up in FILE.
wait_in() {
  for _ in $(seq 300); do
    if grep -q -- "$2" "$1"; then return 0; fi
    sleep 0.2
  done
  echo "never saw '$2' in $1" >&2
  exit 1
}

"$BIN/kubectl" get configmaps --watch -o name >"$RUN/watch.out" 2>>"$RUN/workload.log" &
watcher=$!
trap 'kill $watcher 2>/dev/null || true' EXIT

# create, get, list, paged list, watch
for name in a b c; do k create configmap "$name" --from-literal=x=1; done
k get configmap a
k get configmaps
k get configmaps --chunk-size=1
wait_in "$RUN/watch.out" configmap/c

# patch, then a patch that names a version that is already gone
old=$("$BIN/kubectl" get configmap a -o jsonpath='{.metadata.resourceVersion}')
k patch configmap a -p '{"data":{"x":"2"}}'
if k patch configmap a -p "{\"metadata\":{\"resourceVersion\":\"$old\"},\"data\":{\"x\":\"3\"}}"; then
  echo "the conflicting patch was accepted" >&2
  exit 1
fi

k delete configmap a
k create namespace lab
k delete namespace lab --wait=false

# custom resource
k apply -f - <<'YAML'
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: widgets.lab.example}
spec:
  group: lab.example
  scope: Namespaced
  names: {plural: widgets, singular: widget, kind: Widget}
  versions:
    - name: v1
      served: true
      storage: true
      schema: {openAPIV3Schema: {type: object, x-kubernetes-preserve-unknown-fields: true}}
YAML
k wait --for=condition=Established crd/widgets.lab.example
k create -f - <<'YAML'
apiVersion: lab.example/v1
kind: Widget
metadata: {name: w1, namespace: default}
YAML
k get widgets

# event, created and then updated. A slow run was seen updating one anyway, so we do it on purpose:
# that way the list does not depend on how long the run took.
k create -f - <<'YAML'
apiVersion: v1
kind: Event
metadata: {name: e1, namespace: default}
involvedObject: {kind: ConfigMap, name: b, namespace: default}
reason: Lab
message: an event
type: Normal
YAML
k patch event e1 --type=merge -p '{"count":2}'
k get events

# The API server compacts on a timer. Wait for it, so that the list does not depend on how fast this ran.
wait_in "$RUN/requests.log" '^KV/Compact'
