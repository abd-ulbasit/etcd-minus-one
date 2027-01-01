# shellcheck shell=bash
# The checks of lab/test-cluster.sh on a real cluster and its logs. Sourced by it, which must have T,
# ROOT, logs and caught, and also bad, node and kube. Each check ends its shell with a message when it
# fails, so that "caught" can run one in a subshell and see it fail.
#
# It exists so that the audit policy is checked on the log that a real API server wrote. If it were
# wrong, a run could lack the lines that it is judged on.

# log_has LOG FILTER [jq args]: at least one line of the audit log passes the filter.
log_has() {
  local log=$1 filter=$2
  shift 2
  jq -e -n "$@" "any(inputs; $filter)" "$log" >/dev/null
}

audit_fields() { # LOG: every line has what the judge reads
  local out
  # A refused login has no user, and the reader in internal/record takes it so.
  out=$(jq -c 'select(.stage == null or .stage == "RequestReceived" or .verb == null or .requestURI == null
    or (.user.username == null and .responseStatus.code != 401) or .objectRef.resource == null
    or .responseStatus.code == null)' "$1") ||
    bad "the audit log is not JSON"
  [ -z "$out" ] || bad "a line of the audit log lacks a field or is RequestReceived: $(head -n 1 <<<"$out" | head -c 300)"
}

audit_policy() { # LOG: nothing that the policy leaves out, and no content of a ConfigMap
  local out
  out=$(jq -c '.objectRef as $o | select(
      (["pods", "configmaps", "statefulsets", "deployments"] | index($o.resource) | not)
      or (.verb != "watch" and $o.namespace != "default")
      or (.verb == "watch" and $o.resource != "pods"
        and ($o.resource != "configmaps" or (.user.username | startswith("system:node:") | not)))
      or .responseObject.metadata.managedFields != null
      or ((.requestObject != null or .responseObject != null) and $o.resource == "configmaps"))' "$1") || bad "the audit log is not JSON"
  [ -z "$out" ] || bad "a line of the audit log is more than the policy asks for: $(head -n 1 <<<"$out" | head -c 300)"
}

audit_delete() { # LOG POD: the answer of our delete has the version and the deletion time
  jq -e -n --arg n "$2" '[inputs | select(.verb == "delete" and .objectRef.resource == "pods" and .objectRef.name == $n
      and .stage == "ResponseComplete" and .user.username == "kubernetes-admin")]
    | length > 0 and all(.responseStatus.code == 200 and .responseObject.metadata.resourceVersion != null
      and .responseObject.metadata.deletionTimestamp != null)' "$1" >/dev/null ||
    bad "the delete of pod $2 has no answer with a version and a deletion time in the audit log"
}

# audit_matches LOG MINUS UNTIL: both logs tell of the same writes of our four kinds in default.
# Every accepted write in the audit log has its accepted put or delete call in the log of minus: with
# its version where it has one, else on its key while the request ran. Only a ConfigMap, and the
# Status that answers a delete of a StatefulSet or Deployment, an eviction or a binding, may lack one.
# A deletecollection may delete nothing and is not asked for. The other way round: every accepted call
# up to UNTIL, in seconds, lies within a request for its object.
audit_matches() {
  local out
  out=$(jq -c -n --slurpfile audit "$1" --argjson until "$3" '
    def us: capture("^(?<a>[^.]+)(\\.(?<f>[0-9]+))?Z$")
      | (.a + "Z" | fromdateiso8601) * 1000000 + (((.f // "0") + "000000")[0:6] | tonumber);
    # The two lines of a call, its request and its answer, may stand in either order: two parts of
    # minus write them. So each stream collects what it has, and a call is a stream with both.
    (reduce inputs as $m ({};
        if ($m.call_in.op | IN("put", "delete"))
          and ($m.call_in.key | test("^/registry/(pods|configmaps|statefulsets|deployments)/default/"))
        then .["\($m.stream)"] += {key: $m.call_in.key, t: $m.t_in}
        elif $m.call_in.accepted == true then .["\($m.stream)"] += {revision: $m.call_in.revision}
        else . end) | [.[] | select(.key != null and .revision != null)]) as $calls
    | [$audit[] | select(.verb != "watch" and .responseStatus.code < 300)
        | {verb, resource: .objectRef.resource, sub: (.objectRef.subresource // ""), answer: .responseObject,
           name: (.objectRef.name // .responseObject.metadata.name // ""),
           from: (.requestReceivedTimestamp | us), to: (.stageTimestamp | us)}
        | .key = "/registry/\(.resource)/default/\(.name)"] as $writes
    | (reduce $calls[] as $c ({}; .["\($c.key) \($c.revision)"] = true)) as $made
    | ($writes[] | select(.verb != "deletecollection") | . as $w | .answer.metadata.resourceVersion as $v
        | select(if .resource != "configmaps" and $v != null then $made["\(.key) \($v)"] == null
            elif .resource == "configmaps" or (.answer.kind == "Status" and (.verb == "delete" or (.sub | IN("binding", "eviction"))))
            then any($calls[]; .key == $w.key and .t >= $w.from and .t <= $w.to) | not
            else true end)
        | {"a write without its call": {verb, key, sub, version: $v}}),
      ($calls[] | select(.t <= $until * 1000000) | . as $c | ($c.key | split("/")[2]) as $r
        | select(any($writes[]; (.key == $c.key or (.verb == "deletecollection" and .resource == $r))
            and .from <= $c.t and $c.t <= .to) | not)
        | {"a call without an audit line": $c})' "$2") || bad "the audit log or the log of minus is not JSON"
  [ -z "$out" ] || bad "the audit log and the log of minus differ: $(head -n 3 <<<"$out")"
}

# snapshot NAME: copies of both logs in $T, and in $until the second up to which every call of the copy
# of minus must be in the audit log. The sleeps put all that was asked for before the call ahead of that
# second, and give its requests time to be logged. The audit log is copied first, so that the copy of
# the other has all its writes.
snapshot() {
  sleep 1
  until=$(node "$1" date +%s)
  sleep 3
  jq -cR 'fromjson? // empty' "$(logs "$1")/audit/audit.log" >"$T/audit.log" # the last line may be half written
  sleep 2
  jq -cR 'fromjson? // empty' "$(logs "$1")/minus.jsonl" >"$T/minus.jsonl"
}

# around_etcd NAME: nothing but minus is connected to etcd.
around_etcd() {
  local out
  # In a shell of its own: common.sh sets the names of one cluster, which are not the test's.
  # shellcheck disable=SC2016 # that shell expands them
  out=$(bash -c 'source "$1" "$2" && around_minus' _ "$ROOT/lab/cluster/common.sh" "$1") || bad "cannot ask the node who is connected to etcd"
  [ -z "$out" ] || bad "connected to etcd around minus: $(head -n 2 <<<"$out")"
}

# ours_written LOG RESOURCE SUBRESOURCE VERB NAME: a write by our kubectl is there.
ours_written() {
  # shellcheck disable=SC2016 # jq's variables
  log_has "$1" '.user.username == "kubernetes-admin" and .verb == $v and .objectRef.resource == $r
    and (.objectRef.subresource // "") == $s and (.objectRef.name // "") == $n' \
    --arg r "$2" --arg s "$3" --arg v "$4" --arg n "$5" ||
    bad "the $4 of $2${3:+/$3} $5 is not in the audit log"
}
audit_status() { ours_written "$1" "$2" status patch "$3"; } # LOG RESOURCE NAME
audit_scale() { ours_written "$1" "$2" scale patch "$3"; }
audit_resize() { ours_written "$1" "$2" resize patch "$3"; }
audit_ephemeral() { ours_written "$1" "$2" ephemeralcontainers patch "$3"; }
# subresources LOG [WRAPPER...]: each write of a subresource by our kubectl, checked behind WRAPPER.
subresources() {
  local log=$1 check kind name
  shift
  while read -r check kind name <&3; do "$@" "$check" "$log" "$kind" "$name"; done 3<<'END'
audit_status pods p
audit_status statefulsets web
audit_status deployments dep
audit_scale statefulsets web
audit_scale deployments dep
audit_resize pods p
audit_ephemeral pods p
END
}

audit_rest() { # LOG: the writes and watches that are not of a subresource
  local kind
  for kind in "configmaps cm" "statefulsets web" "deployments dep"; do
    # shellcheck disable=SC2086 # two words
    ours_written "$1" ${kind% *} "" create ${kind#* }
  done
  ours_written "$1" configmaps "" patch cm
  ours_written "$1" configmaps "" update cm
  ours_written "$1" configmaps "" delete cm
  ours_written "$1" pods "" create p
  log_has "$1" '.objectRef.resource == "pods" and .objectRef.subresource == "binding" and .verb == "create"' ||
    bad "no binding of a Pod is in the audit log"
  log_has "$1" '.objectRef.resource == "pods" and .verb == "watch" and .objectRef.namespace == null' ||
    bad "no watch of all Pods is in the audit log"
  log_has "$1" '.objectRef.resource == "configmaps" and .verb == "watch" and .objectRef.name == "cm"
    and (.user.username | startswith("system:node:")) and (.requestURI | contains("sendInitialEvents=true"))' ||
    bad "the node's watch of ConfigMap cm is not in the audit log"
}

# audit_plants LOG MINUS UNTIL: each check of the log, on a copy with one mistake planted.
audit_plants() {
  local log=$1 minus=$2 until=$3 copy=$T/planted.log plant text
  # planted_line TEXT CHECK FILTER: the first line is changed by FILTER.
  planted_line() {
    jq -c -s ".[0] |= ($3) | .[]" "$log" >"$copy"
    caught "$1" "$2" "$copy"
  }
  for plant in 'del(.stage)' 'del(.verb)' 'del(.requestURI)' 'del(.user.username)' 'del(.objectRef.resource)' \
    'del(.responseStatus.code)' '.stage = "RequestReceived"'; do
    planted_line "lacks a field or is RequestReceived" audit_fields "$plant"
  done
  jq -c -s '.[0] |= (del(.user.username) | .responseStatus.code = 401) | .[]' "$log" >"$copy"
  audit_fields "$copy" # a refused login is no mistake
  for plant in '.objectRef.resource = "secrets"' '.verb = "get" | .objectRef.namespace = "kube-system"' \
    '.verb = "watch" | .objectRef.resource = "deployments"' '.responseObject.metadata.managedFields = []' \
    '.objectRef.resource = "configmaps" | .requestObject = {}' '.objectRef.resource = "configmaps" | .responseObject = {}'; do
    planted_line "more than the policy" audit_policy "$plant"
  done
  # Audit lines that say another thing than minus saw. A Status excuses no create.
  for plant in 'del(.responseObject)' '.responseObject = {kind: "Status"}' \
    '.responseObject.metadata.resourceVersion = "1"'; do
    jq -c "if .verb == \"create\" and (.user.username | endswith(\":replicaset-controller\")) then $plant else . end" "$log" >"$copy"
    caught "a write without its call" audit_matches "$copy" "$minus" "$until"
  done
  # Calls that minus lacks: of a Pod, of a ConfigMap, and of a delete answered with a Status.
  for text in pods/default/web-0 configmaps/default/cm deployments/default/dep; do
    jq -c "select(.call_in.key != \"/registry/$text\")" "$minus" >"$T/planted.jsonl"
    caught "a write without its call" audit_matches "$log" "$T/planted.jsonl" "$until"
  done
  # Lines that the audit log lacks: the calls are then in one log only.
  for plant in '.verb == "update"' '.verb == "deletecollection"' '.objectRef.subresource == "eviction"'; do
    jq -c "select(($plant) | not)" "$log" >"$copy"
    caught "a call without an audit line" audit_matches "$copy" "$minus" "$until"
  done
  # And what audit_rest must miss when it is left out.
  while IFS='|' read -r text plant; do
    jq -c "select(($plant) | not)" "$log" >"$copy"
    caught "$text" audit_rest "$copy"
  done <<'END'
create of configmaps cm is not|.verb == "create" and .objectRef.resource == "configmaps"
create of statefulsets web is not|.verb == "create" and .objectRef.resource == "statefulsets"
create of deployments dep is not|.verb == "create" and .objectRef.resource == "deployments"
patch of configmaps cm is not|.verb == "patch" and .objectRef.resource == "configmaps"
update of configmaps cm is not|.verb == "update" and .objectRef.resource == "configmaps"
delete of configmaps cm is not|.verb == "delete" and .objectRef.resource == "configmaps"
create of pods p is not|.verb == "create" and .objectRef.name == "p" and .objectRef.subresource == null
no binding of a Pod|.objectRef.subresource == "binding"
no watch of all Pods|.verb == "watch" and .objectRef.resource == "pods" and .objectRef.namespace == null
node's watch of ConfigMap cm|.verb == "watch" and .objectRef.name == "cm"
END
}

# rotation MANIFEST: the API server is told to keep one file.
rotation() {
  local flag
  for flag in maxsize=1000 maxage=0 maxbackup=0; do
    grep -qE -- "--audit-log-$flag\$" "$1" || bad "the API server does not run with --audit-log-$flag"
  done
}

one_file() { # DIR: rotation has not cut the log
  [ "$(ls "$1")" = audit.log ] || bad "the audit folder holds not just audit.log: $(ls "$1")"
}

# workload NAME: a ConfigMap, a Pod that mounts it, a StatefulSet, a Deployment, and one write of each
# sort. Ends with the delete of the Pod, which is what row 1 looks at.
workload() {
  local name=$1 image
  image=$(node "$name" crictl images -o json | jq -r '[.images[].repoTags[] | select(contains("/pause:"))][0]')
  jq -n --arg image "$image" '
    # A CPU request, because a resize may not change the QoS class of a Pod.
    {containers: [{name: "c", image: $image, resources: {requests: {cpu: "10m"}}}]} as $spec
    | def many(kind; name): {apiVersion: "apps/v1", kind: kind, metadata: {name: name},
        spec: {replicas: 1, selector: {matchLabels: {app: name}}, template: {metadata: {labels: {app: name}}, spec: $spec}}};
    {apiVersion: "v1", kind: "List", items: [
      {apiVersion: "v1", kind: "ConfigMap", metadata: {name: "cm"}},
      {apiVersion: "v1", kind: "Pod", metadata: {name: "p"}, spec: ($spec + {volumes: [{name: "v", configMap: {name: "cm"}}]})},
      (many("StatefulSet"; "web") | .spec.serviceName = "web"), many("Deployment"; "dep")]}' |
    docker exec -i "em1-$name-control-plane" kubectl --kubeconfig /etc/kubernetes/admin.conf create -f - >/dev/null
  kube "$name" wait --for=condition=Ready pod/p --timeout=120s >/dev/null
  kube "$name" rollout status statefulset/web --timeout=120s >/dev/null
  kube "$name" rollout status deployment/dep --timeout=120s >/dev/null
  local mark='{"metadata":{"annotations":{"em1/test":"x"}}}' of
  for of in pod/p statefulset/web deployment/dep; do
    kube "$name" patch "$of" --subresource=status --type=merge -p "$mark" >/dev/null
  done
  kube "$name" scale statefulset/web deployment/dep --replicas=2 >/dev/null
  kube "$name" patch pod p --subresource=resize -p '{"spec":{"containers":[{"name":"c","resources":{"requests":{"cpu":"20m"}}}]}}' >/dev/null
  kube "$name" debug pod/p --image="$image" -c dbg --quiet >/dev/null
  kube "$name" patch configmap cm --type=merge -p "$mark" >/dev/null
  kube "$name" create configmap cm --dry-run=client -o yaml |
    docker exec -i "em1-$name-control-plane" kubectl --kubeconfig /etc/kubernetes/admin.conf replace -f - >/dev/null
  kube "$name" delete configmap cm >/dev/null
  # Legal writes that are answered without the object, and a deletecollection.
  # No "head" on what kubectl writes, here or in "show": it ends the writer with SIGPIPE, and the test.
  of=$(kube "$name" get pods -l app=dep -o jsonpath='{.items[0].metadata.name}')
  echo '{"apiVersion":"policy/v1","kind":"Eviction","metadata":{"name":"'"$of"'","namespace":"default"}}' |
    docker exec -i "em1-$name-control-plane" kubectl --kubeconfig /etc/kubernetes/admin.conf \
      create --raw "/api/v1/namespaces/default/pods/$of/eviction" -f - >/dev/null
  kube "$name" delete --raw '/api/v1/namespaces/default/pods?labelSelector=app%3Ddep' >/dev/null
  kube "$name" delete deployment/dep statefulset/web >/dev/null
  kube "$name" delete pod p --wait=false >/dev/null
}

# show LOG: the lines that issue 124 has to know, as the log has them, with the times and IDs left out.
show() {
  local short='{stage, verb, requestURI, user: .user.username, objectRef: (.objectRef | del(.uid, .resourceVersion)), code: .responseStatus.code,
    answer: (.responseObject.metadata | {name, resourceVersion})}'
  local by
  for by in replicaset-controller statefulset-controller; do
    echo "the create of a Pod by the $by:"
    jq -c -n "first(inputs | select(.verb == \"create\" and .objectRef.resource == \"pods\"
      and .objectRef.subresource == null and (.user.username | endswith(\":$by\")))) | $short" "$1"
  done
  echo "our scale of a StatefulSet and of a Deployment:"
  jq -c "select(.objectRef.subresource == \"scale\" and .user.username == \"kubernetes-admin\") | $short" "$1"
  echo "audit.log has $(wc -l <"$1") lines and $(wc -c <"$1") bytes"
}

# starts_before NAME: the kubelet is ordered after minus, and minus did start before the API server.
starts_before() {
  local after minus api id
  after=$(node "$1" systemctl show kubelet.service -p After --value)
  [[ " $after " == *" minus.service "* ]] || bad "the kubelet is not ordered after minus"
  minus=$(node "$1" sh -c 'date -d "$(systemctl show minus.service -p ExecMainStartTimestamp --value)" +%s')
  id=$(node "$1" crictl ps -q --name kube-apiserver)
  api=$(node "$1" crictl inspect "$id" | jq -r .status.startedAt)
  api=$(node "$1" date -d "$api" +%s)
  [ "$minus" -le "$api" ] || bad "minus started after the API server: at $minus, the API server at $api"
}
