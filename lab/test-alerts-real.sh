# shellcheck shell=bash
# The part of lab/test-alerts.sh that makes clusters. Sourced by it, which has T, bad, exits and caught.
#
# It exists so that each planted mistake is shown to a real Prometheus. If it were wrong, a run with no
# data could read as a run with no alert. It is in no workflow: run it after a change of the two
# programs, of the rules or of the node.
# shellcheck disable=SC2154 # the variables are those of lab/test-alerts.sh

up=$ROOT/lab/cluster/up.sh down=$ROOT/lab/cluster/down.sh alerts=$ROOT/lab/cluster/alerts.sh
foreign="" # set once this test has made the container of "another folder"
finish() {
  local name
  [ -z "$foreign" ] || docker rm -f -v em1-ta-b-ksm >/dev/null 2>&1 || true
  for name in ta-a ta-b; do
    "$alerts" stop "$name" || true
    "$down" "$name" >/dev/null 2>&1 || true
  done
}
trap finish EXIT
trap 'exit 130' HUP INT QUIT TERM

# shellcheck source=lab/test-alerts-cluster.sh
source "$ROOT/lab/test-alerts-cluster.sh"
# sampled NAME SINCE N: there are N samples of keep taken after SINCE.
sampled() {
  range "$1" "$T/$1.some" 'kube_pod_created{job="kube-state-metrics",pod="keep"}' $(($(now) - $2 + 1))
  times "$T/$1.some" true | jq -e --argjson n "$3" 'length >= $n' >/dev/null
}
# ruled NAME SINCE: our rule has a sample after SINCE. After its start Prometheus writes none before the
# third evaluation of the group (rules/group.go of v3.17.0): more than a minute, at an interval of 30s.
# A time that is to count as measured starts after that.
ruled() {
  range "$1" "$T/$1.ruled" 'ALERTS{alertname="EtcdMinusOneKeepExists"}' $(($(now) - $2 + 1))
  jq -e '.data.result | length > 0' "$T/$1.ruled" >/dev/null
}
sees() { # NAME POD
  ask "$1" "$T/$1.pod" /api/v1/query --data-urlencode "query=kube_pod_created{pod=\"$2\"}"
  jq -e '.data.result | length > 0' "$T/$1.pod" >/dev/null || bad "no data about $2"
}
# reviews NAME: how often the API server of NAME was asked whether somebody may do something. The
# kubelet asks it about whoever reads its metrics.
reviews() { kube "$1" get --raw /metrics | awk '/^apiserver_request_total\{.*resource="subjectaccessreviews"/ { sum += $NF } END { print sum + 0 }'; }

for name in ta-a ta-b; do
  t=$(now)
  "$up" "$name" >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "up of $name failed"; }
  echo "up of $name took $(($(now) - t))s"
done
pause=$(node ta-a crictl images | awk '/pause/ { print $1 ":" $2; exit }')
[ -n "$pause" ] || bad "the node has no pause image"

# Another folder's container under our name, on a real Docker.
docker create --name em1-ta-b-ksm --label em1.alerts=em1-ta-b "$NODE_IMAGE" >/dev/null
foreign=1
exits 1 "exist already" "$alerts" start ta-b
exits 1 "did not make: left alone" "$alerts" stop ta-b
docker inspect em1-ta-b-ksm >/dev/null || bad "the container that we did not make is gone"
docker rm -v em1-ta-b-ksm >/dev/null
foreign=""

# The planted files of Prometheus.
for f in noload job broken; do
  mkdir -p "$T/$f"
  cp "$ROOT/lab/cluster/rules.yaml" "$ROOT/lab/cluster/users.yaml" "$T/$f/"
done
# None of these three reads the kubelet: ta-b is the cluster without that job, to compare with ta-a.
for f in noload job broken; do
  awk '/^- job_name: kubelet$/ { exit } 1' "$ROOT/lab/cluster/prometheus.yml" >"$T/$f/prometheus.yml"
done
mkdir -p "$T/oneport"
cp "$ROOT/lab/cluster/rules.yaml" "$ROOT/lab/cluster/users.yaml" "$T/oneport/"
# Port 8081 of the node, where nobody listens: the target is there, and "up" has samples, all of them 0.
sed 's/"@KSM@:8081"/"@NODE@:8081"/' "$ROOT/lab/cluster/prometheus.yml" >"$T/oneport/prometheus.yml"
sed -i.bak '/^rule_files:/d' "$T/noload/prometheus.yml"
sed -i.bak 's/^- job_name: kube-state-metrics$/- job_name: ksm/' "$T/job/prometheus.yml"
cat >>"$T/broken/rules.yaml" <<'END'
- name: planted-slow
  interval: 5m
  rules:
  - alert: PlantedSlow
    expr: vector(0) > 1
- name: planted-broken
  rules:
  - alert: PlantedBroken
    expr: kube_pod_info * on (namespace) kube_pod_info
END
for f in noload/prometheus.yml job/prometheus.yml broken/prometheus.yml broken/rules.yaml oneport/prometheus.yml; do
  ! cmp -s "$T/$f" "$ROOT/lab/cluster/${f#*/}" || bad "the plant $f changed nothing"
done

reviews_a=$(reviews ta-a) reviews_b=$(reviews ta-b) reviews_from=$(now)
t=$(now)
"$alerts" start ta-a
echo "start of the two programs took $(($(now) - t))s, with the download of their images"
CLUSTER_FILES=$T/noload "$alerts" start ta-b >/dev/null
dir=$LAB/cluster-ta-a/alerts
[[ $(ls -l "$dir/kubeconfig") == -rw-------* ]] || bad "the rights of the key are wider"

made=$(now)
for name in ta-a ta-b; do
  kube "$name" run keep "--image=$pause" --image-pull-policy=Never >/dev/null
  kube "$name" get pod keep -o 'jsonpath={.metadata.uid}' >"$T/$name.uid"
done
kube ta-b run only-b "--image=$pause" --image-pull-policy=Never >/dev/null
wait_for 180 "a sample of our rule in ta-a" ruled ta-a "$made"
from_a=$(mark ta-a)

# The rules file is not loaded.
wait_for 180 "two samples of keep in ta-b" sampled ta-b "$made" 2
from_b=$made
: >"$T/ta-b.before"
caught "rules loaded: 0, want" measured ta-b "$from_b"
caught "no sample of our rule" measured ta-b "$from_b"

# Two clusters side by side: each Prometheus sees its own Pods only.
wait_for 90 "data about only-b" sees ta-b only-b
sees ta-a keep
caught "no data about only-b" sees ta-a only-b

# The job under another name.
restart_alerts ta-b "$T/job"
from_b=$(mark ta-b)
# evaluated: every rule was evaluated after a sample of keep under the other name, so ours had its chance.
evaluated() {
  local first
  range ta-b "$T/other" 'kube_pod_created{job="ksm",pod="keep"}' 600
  first=$(jq -e --argjson from "$from_b" '[.data.result[].values[][0] | select(. > $from)] | min | values' "$T/other")
  ask ta-b "$T/rules" /api/v1/rules -d type=alert
  jq -e --argjson first "$first" '[.data.groups[].rules[].lastEvaluation |
    sub("\\.[0-9]+"; "") | fromdateiso8601] | length > 0 and min > $first + 1' "$T/rules"
}
wait_for 180 "an evaluation after the first sample" evaluated
caught "no sample of keep" measured ta-b "$from_b"
caught "no sample of our rule" measured ta-b "$from_b"

# A group that is evaluated rarely, and a rule that cannot be evaluated.
restart_alerts ta-b "$T/broken"
from_b=$(mark ta-b)
wait_for 200 "a failed evaluation" says ta-b "$from_b" "evaluations failed"
caught "group planted-slow is evaluated every 300s" measured ta-b "$from_b"
caught "rules that are not ok: .*PlantedBroken" measured ta-b "$from_b"
caught "evaluations failed" measured ta-b "$from_b"
# The same time with and without the job "kubelet". A review is kept for 5 minutes, so wait for more.
while [ $(($(now) - reviews_from)) -lt 360 ]; do sleep 10; done
echo "access reviews in $(($(now) - reviews_from))s: $(($(reviews ta-a) - reviews_a)) with the job kubelet," \
  "$(($(reviews ta-b) - reviews_b)) without"

# The second port of kube-state-metrics does not answer: nothing but "up" shows it.
restart_alerts ta-b "$T/oneport"
wait_for 180 "a sample of our rule in ta-b" ruled ta-b "$(now)"
from_b=$(mark ta-b)
wait_for 180 "two samples of keep in ta-b" sampled ta-b "$from_b" 2
caught "no sample of up of kube-state-metrics:8081" measured ta-b "$from_b"
problems ta-b "$from_b" >"$T/found"
[ "$(cat "$T/found")" = "no sample of up of kube-state-metrics:8081" ] || bad "more than up shows it: $(cat "$T/found")"
restart_alerts ta-b "$ROOT/lab/cluster"
restarted_b=$(now)

# A clean time, which is the control of all that follows.
wait_for 180 "four samples of keep in ta-a" sampled ta-a "$from_a" 4
measured ta-a "$from_a" || bad "a clean time does not count as measured"
echo "ta-a, clean: $(times "$T/ta-a.keep" true | jq length) samples of keep, all rules ok"
caught "first sample of keep is .*after the start" measured ta-a $((made - 120))
echo "ALERTS: $(jq -c '.data.result |= [.[] | select(.metric.alertname == "EtcdMinusOneKeepExists") | .values |= .[-2:]]' "$T/ta-a.alerts")"
echo "keep: $(jq -c '.data.result[].values |= .[-2:]' "$T/ta-a.keep")"
echo "lease: $(jq -c '.data.result[].values |= .[-2:]' "$T/ta-a.lease")"
echo "rules: $(jq -c '.data.groups |= [.[] | select(.name == "em1") | del(.rules[].alerts)]' "$T/ta-a.rules")"
echo "counters: $(grep -E '^prometheus_rule_(evaluation_failures|group_iterations_missed)_total\{.*em1"' "$T/ta-a.metrics" | tr '\n' ';')"
echo "memory: $(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' em1-ta-a-ksm em1-ta-a-prometheus | tr '\n' ';')"

# The user of kube-state-metrics: it lists Pods, may not read a Secret, and has its name in the audit log.
as_ksm() { # kubectl arguments...
  docker exec -i em1-ta-a-control-plane sh -c 'umask 077; cat >/tmp/ksm && kubectl --kubeconfig /tmp/ksm "$@"; status=$?; rm /tmp/ksm; exit $status' _ "$@" <"$dir/kubeconfig"
}
as_ksm get pods -A -o name >/dev/null || bad "the user of kube-state-metrics cannot list Pods"
exits 1 'User "kube-state-metrics" cannot list resource "secrets"' as_ksm get secrets -A
echo "a list of Secrets: $(head -n 1 "$T/out")"
exits 1 'User "kube-state-metrics" cannot get resource "secrets"' as_ksm -n kube-system get secret any
audit=$(grep -F '"userAgent":"kube-state-metrics' "$LAB/cluster-ta-a/node/audit/audit.log" || true)
[ -n "$audit" ] || bad "no watch of kube-state-metrics in the audit log"
! grep -qvF '"username":"kube-state-metrics"' <<<"$audit" || bad "kube-state-metrics has another name in the audit log"
echo "in the audit log: $(jq -r '"\(.user.username) \(.verb) \(.objectRef.resource)"' <<<"$audit" | sort | uniq -c | tr '\n' ';')"
! docker logs em1-ta-a-ksm 2>&1 | grep -i forbidden || bad "kube-state-metrics was refused something"

# The user at the kubelet: its metrics, and nothing else there or at the API server.
as_kubelet_reader() { # URL: the status of the answer, asked with its certificate
  docker exec -i em1-ta-a-control-plane sh -c 'umask 077; cat >/tmp/pem && curl -sk --cert /tmp/pem --key /tmp/pem -o /dev/null -w "%{http_code}" "$1"; rm /tmp/pem' _ "$1" <"$dir/kubelet/kubelet.pem"
}
for asked in 200:https://localhost:10250/metrics 403:https://localhost:10250/pods 403:https://localhost:10250/configz \
  403:https://localhost:6443/api/v1/secrets 403:https://localhost:6443/api/v1/pods 403:https://localhost:6443/api/v1/nodes; do
  got=$(as_kubelet_reader "${asked#*:}")
  [ "$got" = "${asked%%:*}" ] || bad "the user of Prometheus at the kubelet got $got for ${asked#*:}, want ${asked%%:*}"
done
echo "the user at the kubelet: 200 for /metrics, 403 for all else that was tried"
# What the job kubelet costs.
echo "audit lines with that user: $(grep -c em1-prometheus-kubelet "$LAB/cluster-ta-a/node/audit/audit.log" || true)," \
  "with an access review: $(grep -c subjectaccessreviews "$LAB/cluster-ta-a/node/audit/audit.log" || true)," \
  "lines of the log of minus with one: $(grep -c subjectaccessreviews "$LAB/cluster-ta-a/node/minus.jsonl" || true)"
ask ta-a "$T/samples" /api/v1/query --data-urlencode 'query=scrape_samples_scraped'
echo "samples of one scrape: $(jq -c '[.data.result[] | {(.metric.instance): .value[1]}] | add' "$T/samples")"
ask ta-a "$T/tsdb" /api/v1/status/tsdb
echo "series in Prometheus: $(jq .data.headStats.numSeries "$T/tsdb"), on disk: $(docker exec em1-ta-a-prometheus du -sk /prometheus | cut -f1) KiB" \
  "after $(($(now) - reviews_from))s"
range ta-a "$T/up" 'up{job="kubelet"}' $(($(now) - from_a))
jq -e '[.data.result[].values[][1]] | length > 0 and all(. == "1")' "$T/up" >/dev/null || bad "the kubelet was not read every time: $(cat "$T/up")"

# kube-state-metrics stopped for one minute. The sleep is the length of the plant.
docker stop em1-ta-a-ksm >/dev/null
sleep 60
caught "last sample of keep is .*before the end" measured ta-a "$from_a"
docker start em1-ta-a-ksm >/dev/null
back=$(now)
wait_for 150 "samples after kube-state-metrics is back" sampled ta-a "$back" 2
caught "a gap of .* of keep" measured ta-a "$from_a"

# Prometheus paused for two minutes, and in the same time no sample in ta-b.
from_a=$(mark ta-a)
wait_for 150 "samples of keep in ta-a" sampled ta-a "$from_a" 2
measured ta-a "$from_a" || bad "ta-a does not count as measured before the pause"
wait_for 150 "samples of keep in ta-b" sampled ta-b "$restarted_b" 2
from_b=$(mark ta-b)
wait_for 150 "samples of keep in ta-b" sampled ta-b "$from_b" 2
measured ta-b "$from_b" || bad "ta-b does not count as measured before its plant"
docker stop em1-ta-b-ksm >/dev/null
docker pause em1-ta-a-prometheus >/dev/null
caught "the question .* failed" measured ta-a "$from_a" # it runs into its 10 s
sleep 60
mid=$(now)
sleep 60
caught "last sample of keep is 1[0-9][0-9]s before the end" measured ta-b "$from_b"
docker unpause em1-ta-a-prometheus >/dev/null
docker start em1-ta-b-ksm >/dev/null
back=$(now)
wait_for 150 "samples after Prometheus runs again" sampled ta-a "$back" 2
caught "a gap of .* of keep" measured ta-a "$from_a"
caught "evaluations were missed" measured ta-a "$from_a"
ask ta-a "$T/moment" /api/v1/query --data-urlencode 'query=ALERTS{alertname="EtcdMinusOneKeepExists"}' -d "time=$mid"
echo "asked about one moment inside the pause, it still answers with $(jq '.data.result | length' "$T/moment") alert"

# The API server stopped while both programs run: keep stays, the Lease stands still.
wait_for 150 "samples of keep in ta-b" sampled ta-b "$back" 2
from_b=$(mark ta-b)
wait_for 150 "samples of keep in ta-b" sampled ta-b "$from_b" 2
measured ta-b "$from_b" || bad "ta-b does not count as measured before the API server stops"
node ta-b mv /etc/kubernetes/manifests/kube-apiserver.yaml /etc/kubernetes/held.yaml
wait_for 240 "the Lease to stand still" says ta-b "$from_b" "the Lease of the node stands still"
caught "the Lease of the node stands still" measured ta-b "$from_b"
# Both ports of kube-state-metrics answer without the API server. The kubelet's "up" is not asked here.
! grep -E "of keep|of our rule|of up of kube-state|not ok|missed|failed" "$T/found" || bad "more than the Lease shows the stop"
echo "with the API server stopped, only this shows it: $(cat "$T/found")"
node ta-b mv /etc/kubernetes/held.yaml /etc/kubernetes/manifests/kube-apiserver.yaml
back=$(now)
fresh_lease() {
  range ta-b "$T/lease" 'kube_lease_renew_time{namespace="kube-node-lease"}' 40
  jq -e '[.data.result[].values[] | .[0] - (.[1] | tonumber)] | length > 0 and .[-1] < 30' "$T/lease"
}
wait_for 240 "the Lease to move again" fresh_lease
echo "kube-state-metrics heard the API server again $(($(now) - back))s after it was started"
range ta-b "$T/up" 'up{job="kubelet"}' $(($(now) - from_b))
echo "the kubelet's metrics around that stop, 1 read and 0 not: $(jq -c '[.data.result[].values[][1] | tonumber]' "$T/up")"

# stop works on a paused container too, and down.sh is not bothered by what alerts.sh made.
docker pause em1-ta-a-prometheus >/dev/null
for name in ta-a ta-b; do
  "$alerts" stop "$name"
  [ -z "$(docker ps -aq --filter "label=em1.alerts=em1-$name")" ] || bad "a container of $name is left"
  [ ! -e "$LAB/cluster-$name/alerts/kubeconfig" ] || bad "the key of $name is left"
  [ -s "$LAB/cluster-$name/alerts/prometheus.log" ] || bad "the log of Prometheus of $name was not saved"
  "$down" "$name" >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "down.sh of $name failed"; }
done
