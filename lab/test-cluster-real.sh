# shellcheck shell=bash
# The part of lab/test-cluster.sh that makes clusters. Sourced by it, which has up, down, T, bad, said,
# exits and caught.
#
# It exists so that the scripts are checked on real clusters and real signals. If it were wrong, a
# cluster could be left behind, or somebody else's removed, without a test noticing.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

names="tc-a tc-b tc-etcd tc-both tc-nolog tc-nominus tc-part tc-noanswer tc-noupdate tc-nosub tc-sig tc-foreign"
foreign=em1-tc-foreign-control-plane
finish() {
  local name pid
  docker rm -f -v "$foreign" >/dev/null 2>&1 || true
  docker volume rm em1-tc-left >/dev/null 2>&1 || true
  docker network rm em1-tc-left >/dev/null 2>&1 || true
  for name in $names; do
    # A signal to the test alone can leave an up.sh at work, which down.sh would not touch.
    pid=$(cat "$LAB/cluster-$name.lock" 2>/dev/null || true)
    if [[ -n $pid && "$(ps -ww -p "$pid" -o command= 2>/dev/null) " == *"up.sh $name "* ]]; then
      kill -TERM "$pid" 2>/dev/null || true
      while kill -0 "$pid" 2>/dev/null; do sleep 1; done
    fi
    "$down" "$name" >/dev/null 2>&1 || true
    [ -z "$(ids "$name")" ] || echo "lab/test-cluster.sh: a container of em1-$name is left" >&2
  done
}
# shellcheck disable=SC2034 # leave, of test-cluster-stop.sh, calls it
at_end=finish

node() { docker exec "em1-$1-control-plane" "${@:2}"; } # NAME COMMAND...
kube() { node "$1" kubectl --kubeconfig /etc/kubernetes/admin.conf "${@:2}"; }
ids() { docker ps -aq --filter "label=io.x-k8s.kind.cluster=em1-$1"; }
volumes() { docker volume ls -q | sort; }
logs() { echo "$LAB/cluster-$1/node"; }

# nothing_left NAME VOLUMES: no container, volume, lock, kubeconfig or kind process of the cluster is
# there. VOLUMES is what "volumes" said before it was made. The only network that may stay is "kind".
nothing_left() {
  [ -z "$(ids "$1")" ] || bad "a container of em1-$1 is left"
  [ "$(volumes)" = "$2" ] || bad "a volume is left or gone: $(diff <(echo "$2") <(volumes) || true)"
  [ ! -e "$LAB/cluster-$1.lock" ] || bad "the lock of $1 is left"
  [ ! -e "$LAB/cluster-$1/kubeconfig" ] || bad "the kubeconfig of $1 is left"
  ! pgrep -f "create cluster --name em1-$1 " >/dev/null || bad "kind is still making em1-$1"
  [ "$(docker network ls --format '{{.Name}}' | grep -vxE 'bridge|host|none|kind' | sort)" = "$networks" ] ||
    bad "a network is left"
}
networks=$(docker network ls --format '{{.Name}}' | grep -vxE 'bridge|host|none|kind' | sort || true)

# timed WHAT COMMAND...: say how long it took.
timed() {
  local what=$1 from=$SECONDS status=0
  shift
  "$@" || status=$?
  echo "$what took $((SECONDS - from))s"
  return "$status"
}

# One good cluster, with flags for minus.
before_a=$(volumes)
timed "up (first, with the download of kind and of the node image)" \
  "$up" tc-a -late=1s -skip-change=DELETE:/registry/configmaps/default/ghost >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "up failed"; }
cat "$T/out"
said "^up: cluster em1-tc-a"
first=$(head -n 1 "$(logs tc-a)/minus.jsonl")
run_line() { # LINE: minus writes its log in the normal format, as part B and with its flags
  [[ $1 == *'"part":"B"'*'"flag":"skip-change","target":"DELETE:/registry/configmaps/default/ghost","late_us":1000000'* ]] ||
    bad "the run line lacks part or flags: $1"
}
run_line "$first"
caught "lacks part or flags" run_line "${first/1000000/0}"
if [ "$(git -C "$ROOT" rev-parse --absolute-git-dir)" = "$(git -C "$ROOT" rev-parse --path-format=absolute --git-common-dir)" ]; then
  [[ $first == *'"commit":"'"$(git -C "$ROOT" rev-parse HEAD)"* ]] || bad "the run line has not the commit: $first"
fi
echo "run line: $first"
# log_limit NAME: the running kubelet itself says that it begins a new file of a container's log only at
# 1000Mi. With its default of 10Mi, "crictl logs" would lose the beginning of a long log without a word.
log_limit() {
  local got
  got=$(kube "$1" get --raw "/api/v1/nodes/em1-$1-control-plane/proxy/configz" |
    jq -r .kubeletconfig.containerLogMaxSize) || bad "cannot get the configz of the kubelet of $1"
  [ "$got" = 1000Mi ] || bad "the kubelet of $1 cuts a container's log at $got, not at 1000Mi"
  echo "the kubelet of $1 cuts a container's log at $got"
}
log_limit tc-a
image_is() { [ "$(docker inspect -f '{{.Config.Image}}' em1-tc-a-control-plane)" = "$1" ] || bad "the node has another image"; }
image_is "$NODE_IMAGE"
caught "another image" image_is kindest/node:v1.37.0
id_a=$(ids tc-a)
caught "a container of em1-tc-a is left" nothing_left tc-a "$before_a"

# The same name twice, refused by the lock, and without the lock by what Docker has.
size=$(wc -c <"$(logs tc-a)/minus.jsonl")
exits 1 "the name tc-a is in use" "$up" tc-a
mv "$LAB/cluster-tc-a.lock" "$T/lock"
exits 1 "a cluster em1-tc-a exists already" "$up" tc-a
mv "$T/lock" "$LAB/cluster-tc-a.lock"
[ "$(ids tc-a)" = "$id_a" ] && [ "$(wc -c <"$(logs tc-a)/minus.jsonl")" -ge "$size" ] || bad "a second up.sh touched the first cluster"

log=$(logs tc-a)/audit/audit.log
starts_before tc-a
workload tc-a
show "$log"
echo "memory of the node: $(docker stats --no-stream --format '{{.MemUsage}}' em1-tc-a-control-plane)"
echo "disk in the node's volume: $(node tc-a du -sh /var | cut -f1), in the run folder: $(du -sh "$LAB/cluster-tc-a" | cut -f1)"
audit_fields "$log"
audit_policy "$log"
audit_delete "$log" p
snapshot tc-a
audit_matches "$T/audit.log" "$T/minus.jsonl" "$until"
around_etcd tc-a
subresources "$log"
audit_rest "$log"
one_file "$(logs tc-a)/audit"
node tc-a cat /etc/kubernetes/manifests/kube-apiserver.yaml >"$T/manifest"
rotation "$T/manifest"
echo "the audit log passed"
audit_plants "$T/audit.log" "$T/minus.jsonl" "$until"
sed 's/audit-log-maxsize=1000/audit-log-maxsize=10/' "$T/manifest" >"$T/manifest.planted"
caught "does not run with --audit-log-maxsize" rotation "$T/manifest.planted"
mkdir "$T/two" && touch "$T/two/audit.log" "$T/two/audit-2027.log"
caught "holds not just audit.log" one_file "$T/two"

# minus dies. Neither systemd nor a restart of the kubelet may start it again.
stays_dead() {
  # The restart returns once minus, which the kubelet wants and comes after, has been started or not.
  # The 15 s only add room.
  node tc-a systemctl restart kubelet.service
  sleep 15
  [ "$(node tc-a systemctl is-active minus.service || true)" != active ] || bad "minus was started again"
  [ "$(wc -c <"$(logs tc-a)/minus.jsonl")" -eq "$size" ] || bad "minus.jsonl changed after minus died"
}
node tc-a systemctl kill -s KILL minus.service
sleep 2
size=$(wc -c <"$(logs tc-a)/minus.jsonl")
stays_dead
node tc-a sh -c 'mkdir -p /etc/systemd/system/minus.service.d &&
  printf "[Service]\nExecStartPre=\n" >/etc/systemd/system/minus.service.d/plant.conf && systemctl daemon-reload'
caught "started again" stays_dead
caught "minus started after the API server" starts_before tc-a
node tc-a systemctl kill -s KILL minus.service
sleep 2

# Two clusters side by side. Each one's writes are in its own log, and in no other.
timed "up (second, beside the first)" "$up" tc-b >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "up of a second cluster failed"; }
grep " took " "$T/out"
kube tc-b create configmap only-b >/dev/null
# only_in NAME OTHER: the write of only-b is in the log of NAME and not in that of OTHER.
only_in() {
  local key=/registry/configmaps/default/only-b
  grep -q "$key" "$(logs "$1")/minus.jsonl" || bad "the write is not in the log of $1"
  ! grep -q "$key" "$(logs "$2")/minus.jsonl" || bad "the write is also in the log of $2"
}
only_in tc-b tc-a
caught "not in the log of tc-a" only_in tc-a tc-b
# A cluster that was made anyway with etcd itself beside minus: both the connections and the logs say so.
node tc-b sed -i 's#--etcd-servers=http://127.0.0.1:2377#&,http://127.0.0.1:2378#' /etc/kubernetes/manifests/kube-apiserver.yaml
went_around() { ! (around_etcd tc-b) >/dev/null 2>&1 && kube tc-b get --raw /readyz >/dev/null 2>&1; }
end=$((SECONDS + 180))
until went_around; do
  [ "$SECONDS" -lt "$end" ] || bad "the API server did not come back with two addresses of etcd"
  sleep 2
done
for i in $(seq 20); do kube tc-b create configmap "half-$i" >/dev/null; done
snapshot tc-b
caught "connected to etcd around minus" around_etcd tc-b
caught "a write without its call" audit_matches "$T/audit.log" "$T/minus.jsonl" "$until"

# The first is taken down after its minus died: it says so, removes all of its own and nothing else.
exits 1 "minus ended before" "$down" tc-a
echo "plant caught by down.sh: $(head -n 1 "$T/out")"
[ -z "$(ids tc-a)" ] && [ ! -e "$LAB/cluster-tc-a.lock" ] || bad "down.sh left the first cluster or its lock"
[ "$(kube tc-b get configmap only-b -o name)" = configmap/only-b ] || bad "down.sh of one cluster hurt the other"

# A good cluster goes, with a signal to down.sh while it works: it finishes, and minus ends well.
set -m
"$down" tc-b >"$T/out" 2>&1 &
pid=$!
set +m
from=$SECONDS
# Once minus has stopped, down.sh still has three looks of a second each before it can end.
until grep -q '"kind":"end"' "$(logs tc-b)/minus.jsonl"; do kill -0 "$pid" || break; sleep 0.1; done
kill -TERM -- "-$pid" || bad "down.sh was done before the signal"
wait "$pid" || { cat "$T/out" >&2; bad "down.sh failed after a signal"; }
echo "down took $((SECONDS - from))s"
ended() { [[ $(tail -n 1 "$(logs "$1")/minus.jsonl") == *'"kind":"end"'* ]] || bad "minus.jsonl of $1 has no end line"; }
ended tc-b
caught "has no end line" ended tc-a # its minus was killed
# Both are gone, so the volumes are those from before the first.
nothing_left tc-b "$before_a"
nothing_left tc-a "$before_a"

# Another project's container under the name of one of ours: refused, and left alone.
docker create --name "$foreign" --label io.x-k8s.kind.cluster=em1-tc-foreign "$NODE_IMAGE" >/dev/null
still_there() { docker inspect "$foreign" >/dev/null 2>&1 || bad "the container that we did not make is gone"; }
exits 1 "exists already" "$up" tc-foreign
still_there
exits 1 "did not make" "$down" tc-foreign
still_there
# The same down.sh, but taking every container of the name for its own.
mkdir -p "$T/plant" && cp -R "$ROOT/lab" "$T/plant/lab"
sed 's/^  return 1$/  return 0/' "$ROOT/lab/cluster/common.sh" >"$T/plant/lab/cluster/common.sh"
"$T/plant/lab/cluster/down.sh" tc-foreign >/dev/null 2>&1 || true
caught "we did not make is gone" still_there

# What nothing_left looks for besides containers, each left there on purpose.
before=$(volumes)
: >"$LAB/cluster-tc-b.lock"
caught "the lock of tc-b is left" nothing_left tc-b "$before"
rm "$LAB/cluster-tc-b.lock"
: >"$LAB/cluster-tc-b/kubeconfig"
caught "the kubeconfig of tc-b is left" nothing_left tc-b "$before"
rm "$LAB/cluster-tc-b/kubeconfig"
docker volume create em1-tc-left >/dev/null
caught "a volume is left or gone" nothing_left tc-b "$before"
docker volume rm em1-tc-left >/dev/null
docker network create em1-tc-left >/dev/null
caught "a network is left" nothing_left tc-b "$before"
docker network rm em1-tc-left >/dev/null
bash -c 'exec -a "kind create cluster --name em1-tc-b x" sleep 30' &
other=$!
until pgrep -f "create cluster --name em1-tc-b " >/dev/null; do kill -0 "$other"; sleep 0.1; done
caught "kind is still making" nothing_left tc-b "$before"
{ kill "$other" && wait "$other"; } 2>/dev/null || true

# planted NAME SED FILE: a copy of the node's files with one of them changed, which must change it.
planted() {
  rm -rf "${T:?}/$1" && cp -R "$ROOT/lab/cluster" "$T/$1"
  sed -E "$2" "$ROOT/lab/cluster/$3" >"$T/$1/$3"
  ! cmp -s "$ROOT/lab/cluster/$3" "$T/$1/$3" || bad "the plant $1 changed nothing"
}
# no_up NAME TEXT FILES [flags]: up.sh fails for this reason and leaves nothing.
no_up() {
  local name=$1 text=$2 files=$3 before
  shift 3
  before=$(volumes)
  timed "up.sh of $name, which fails," exits 1 "$text" env CLUSTER_FILES="$files" "$up" "$name" "$@"
  echo "plant caught by up.sh ($name): $(grep -A3 -E -- "$text" "$T/out" | head -n 4)"
  nothing_left "$name" "$before"
}
planted etcd-itself 's/(value: "http:.*):2377"/\1:2378"/' kind.yaml
no_up tc-etcd "are not of minus" "$T/etcd-itself"
planted both 's/(value: "http:.*):2377"/\1:2377,http:\/\/127.0.0.1:2378"/' kind.yaml
no_up tc-both "are not of minus" "$T/both"
planted nolog 's/-log minus.jsonl/-log other.jsonl/' minus.service
no_up tc-nolog "is not in the log of minus\$" "$T/nolog"
no_up tc-nominus "minus did not start" "$ROOT/lab/cluster" -no-such-flag
said "flag provided but not defined: -no-such-flag"
planted part-a 's/-part B/-part A/' minus.service
no_up tc-part "the run line of minus.jsonl does not say" "$T/part-a"

# plant_policy NAME SED [SED2 [SED3]]: a cluster with that audit policy, and the workload in it. SED2
# changes 20-minus.conf and SED3 kind.yaml, for a second plant in the same cluster.
plant_policy() {
  planted "$1" "$2" audit-policy.yaml
  [ -z "${3:-}" ] || sed "$3" "$ROOT/lab/cluster/20-minus.conf" >"$T/$1/20-minus.conf"
  if [ -n "${4:-}" ]; then
    sed "$4" "$ROOT/lab/cluster/kind.yaml" >"$T/$1/kind.yaml"
    ! cmp -s "$ROOT/lab/cluster/kind.yaml" "$T/$1/kind.yaml" || bad "the plant of kind.yaml for $1 changed nothing"
  fi
  before=$(volumes)
  CLUSTER_FILES="$T/$1" "$up" "$1" >"$T/out" 2>&1 || { cat "$T/out" >&2; bad "up of $1 failed"; }
  workload "$1"
  log=$(logs "$1")/audit/audit.log
}
# This one also lacks the order of the kubelet after minus.
plant_policy tc-noanswer 's/^- level: RequestResponse$/- level: Metadata/' '/^After=/d'
caught "no answer with a version" audit_delete "$log" p
snapshot tc-noanswer
caught 'a write without its call.*"version":null' audit_matches "$T/audit.log" "$T/minus.jsonl" "$until"
caught "not ordered after minus" starts_before tc-noanswer
# And here a minus that is killed when it should stop: down.sh must see that the end line is missing.
node tc-noanswer sh -c 'mkdir -p /etc/systemd/system/minus.service.d &&
  printf "[Service]\nKillSignal=SIGKILL\n" >/etc/systemd/system/minus.service.d/plant.conf && systemctl daemon-reload'
exits 1 "minus did not end well" "$down" tc-noanswer
echo "plant caught by down.sh: $(head -n 1 "$T/out")"
nothing_left tc-noanswer "$before"
# Without "update", the writes of the controllers are in the log of minus alone. The limit of the logs
# stands here under a wrong name, and in tc-nosub not at all.
plant_policy tc-noupdate 's/create, update, patch/create, patch/' '' 's/containerLogMaxSize:/containerLogMaxsize:/'
caught "cuts a container's log at 10Mi" log_limit tc-noupdate
snapshot tc-noupdate
caught "a call without an audit line" audit_matches "$T/audit.log" "$T/minus.jsonl" "$until"
"$down" tc-noupdate >/dev/null
nothing_left tc-noupdate "$before"
plant_policy tc-nosub 's#, (pods|statefulsets|deployments)/[a-z]+##g' '' '/containerLogMaxSize:/d'
caught "cuts a container's log at 10Mi" log_limit tc-nosub
subresources "$log" caught "is not in the audit log"
"$down" tc-nosub >/dev/null
nothing_left tc-nosub "$before"
