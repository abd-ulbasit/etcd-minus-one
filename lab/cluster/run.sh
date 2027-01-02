#!/usr/bin/env bash
# Make whole runs of rows in a cluster and judge each. Usage: lab/cluster/run.sh ROW:VARIANT..., as in
# lab/cluster/run.sh 4:break 4:twin. Rows are 1, 4, 5 and 7, variants break, twin and clean.
# Each run does run A on a bare etcd, then run B in a cluster of its own with the alerts beside it, is
# collected into .lab/cluster-runs/rowROW-VARIANT-ID and judged by "verdict run". The verdict goes into
# .lab/cluster-verdicts/ and the screen gets "accepted" or "refused", never an answer. Runs that are
# given together go side by side, each with its own names, folders and four ports from PORT_BASE
# (17500 by default). CLUSTER_QUICK=1 makes each of the three steps 4 minutes long: that does not count.
#
# It exists so that a whole run is one command. If it were wrong, a run could be judged under another
# row's flag, a run that went wrong on the way could pass, or a cluster could be left behind.
# SC2329: "step" and traps call the functions. SC2031: common.sh is sourced in a subshell on purpose.
# shellcheck disable=SC2329,SC2031
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/../env.sh"
self=$ROOT/lab/cluster/run.sh
marker=/registry/configmaps/default/go

# Run A, inside lab/run.sh while its etcd and minus are up. Only row 7 stops etcd, in break and twin.
if [ "${1:-}" = in-a ]; then # RAW ROW VARIANT
  etcd=()
  [ "$3" != 7 ] || [ "$4" = clean ] || etcd=(-etcd-command "'$ROOT/lab/etcd.sh'") # sh runs it
  exec "$CLUSTER_BIN/judge" -endpoint "127.0.0.1:$MINUS_PORT" -data-dir "$RUN/etcd-data" \
    -save "$2/a/saved" -run "$RUN_ID" ${etcd[@]+"${etcd[@]}"} -cluster-row "$3" -variant "$4"
fi

# flags_of ROW VARIANT: what minus gets in both runs. The list is our own and not read from
# internal/rows, which is the judge's: it compares the flags in the log of minus with its own.
flags_of() {
  local flag=""
  case $1 in
    1) flag="-skip-change=UPDATE:/registry/pods/default/web-0 -after=$marker" ;;
    4) flag=-early-progress=CREATE:/registry/configmaps/default/ghost ;;
    5) flag="-drop-condition=UPDATE:/registry/deployments/default/web -after=$marker" ;;
    7) ;; # no flag: its twin differs in the second stop of etcd
  esac
  [ "$2" != clean ] || flag=""
  [ "$2" != twin ] || [ -z "$flag" ] || flag="$flag -late=2s"
  echo "$flag"
}

fail() { echo "lab/cluster/run.sh: $1" >&2; exit 1; }
refuse() { echo "lab/cluster/run.sh: $1" >&2; exit 2; }
in_node() { docker exec "$node" "$@"; }
# container NAME: the ID of the one running container of this name in the node.
container() {
  local id
  id=$(in_node crictl --timeout 10s ps --name "^$1\$" -q)
  [[ $id =~ ^[A-Za-z0-9._-]+$ ]] || { echo "want one running container $1, found '$id'" >&2; return 1; }
  echo "$id"
}

# The steps of one run. Each runs with its output in a log of its own, and under "set -e".
run_a() {
  local flags
  flags=$(flags_of "$row" "$variant")
  env RUN_NAME="ca-$name" PORT_BASE="$port" RUN_ID="$id" MINUS_BIN="$bin/minus" CLUSTER_BIN="$bin" \
    ${flags:+"MINUS_FLAGS=$flags"} "$ROOT/lab/run.sh" etcd "$self" in-a "$raw" "$row" "$variant"
  cp "$LAB/ca-$name/minus.jsonl" "$raw/a/"
}
start_cluster() {
  local flags=()
  read -r -a flags <<<"$(flags_of "$row" "$variant")"
  RUN_ID=$id "$ROOT/lab/cluster/up.sh" "$name" ${flags[@]+"${flags[@]}"}
}
# want.json says what the run was meant to be. The versions are asked of the programs that run.
write_want() {
  local kubernetes etcd etcd_id network version='^v?[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]*$'
  kubernetes=$(in_node kubectl --kubeconfig /etc/kubernetes/admin.conf get --raw /version |
    sed -n 's/.*"gitVersion": *"\([^"]*\)".*/\1/p')
  etcd_id=$(container etcd)
  etcd=$(in_node crictl --timeout 10s exec "$etcd_id" etcd --version | sed -n 's/^etcd Version: *//p')
  network=$(docker network inspect -f '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' kind |
    grep -v : | head -n 1)
  [[ $kubernetes =~ $version ]] || { echo "the node gave '$kubernetes' as the version of Kubernetes" >&2; return 1; }
  [[ $etcd =~ $version ]] || { echo "the node gave '$etcd' as the version of etcd" >&2; return 1; }
  printf '{"row": %s, "variant": "%s", "run": "%s", "cluster": true, "network": "%s", "kubernetes": "%s", "etcd": "%s"}\n' \
    "$row" "$variant" "$id" "$network" "$kubernetes" "$etcd" >"$raw/want.json"
}
steps_of_row() {
  local image
  cp "$bin/clusterrun" "$ROOT/lab/cluster/rules.yaml" "$nodedir/"
  # Row 7 stops etcd: the client looks for the script that does it at /em1/etcd.sh.
  [ "$row" != 7 ] || cp "$ROOT/lab/cluster/etcd.sh" "$nodedir/"
  mkdir -p "$nodedir/out" # ours, so that we can remove it: the node writes as root
  image=$(in_node crictl images | awk '$1 ~ /\/pause$/ { print $1 ":" $2 }' | sort | tail -n 1)
  [ -n "$image" ] || { echo "the node has no pause image" >&2; return 1; }
  # In the background: a signal then stops this script at once, and removing the node ends the client.
  docker exec "$node" /em1/clusterrun -row "$row" -variant "$variant" -run "$id" -out /em1/out -image "$image" \
    -minutes "$minutes" -prometheus "http://em1-$name-prometheus:9090" -rules /em1/rules.yaml &
  wait $!
}
# The end of the run is one moment for both logs: nothing writes to etcd once the API server is gone,
# and down.sh then stops minus. The kubelet goes first, or it would start the API server again.
end_of_run() {
  local others apiserver left
  # Asked once more, as up.sh does at the start: reads around minus are in neither log.
  others=$(source "$ROOT/lab/cluster/common.sh" "$name" && around_minus)
  [ -z "$others" ] || { echo "connections to etcd are not of minus: $(head -n 1 <<<"$others")" >&2; return 1; }
  in_node systemctl stop kubelet
  apiserver=$(container kube-apiserver) # fails if it ended by itself
  in_node crictl --timeout 10s stop -t 70 "$apiserver"
  left=$(in_node crictl --timeout 10s ps --name '^kube-apiserver$' -q)
  [ -z "$left" ] || { echo "the API server still runs after our stop" >&2; return 1; }
  # minus and the API server write as root. Others than root must be able to copy their logs.
  in_node chmod -R a+rX /em1
}
take_down() {
  "$ROOT/lab/cluster/down.sh" "$name"
  made=""
}
collect() {
  local file
  cp "$nodedir/minus.jsonl" "$raw/b/"
  cp "$nodedir/audit/audit.log" "$raw/b/audit.jsonl"
  # A file that is not there is for collect.sh to name.
  for file in cluster.jsonl metrics.jsonl alerts.jsonl apiserver-1.log apiserver-2.log; do
    [ ! -f "$nodedir/out/$file" ] || cp "$nodedir/out/$file" "$raw/b/"
  done
  "$ROOT/lab/collect.sh" "$raw" "$dest"
}

# step WHAT COMMAND...: run it with its output in the log of the step, and say how long it took.
step() {
  local from=$SECONDS
  doing=$1
  log=$logs/${doing// /-}.log
  shift
  echo "$tag: $doing started" >&2
  "$@" >>"$log" 2>&1
  echo "$tag: $doing done in $((SECONDS - from))s" >&2
}

# remove_cluster: the alerts first, then the node. Both are called on every way out.
remove_cluster() {
  local into=$logs/removing.log
  : >>"$into" || into=/dev/null # a log that cannot be opened would keep both from being called
  "$ROOT/lab/cluster/alerts.sh" stop "$name" >>"$into" 2>&1 ||
    say "$tag: the alerts may be left: lab/cluster/alerts.sh stop $name"
  # down.sh also ends with 1 when it removed all and minus did not end well.
  "$ROOT/lab/cluster/down.sh" "$name" >>"$into" 2>&1 || grep -q "^down: no cluster" "$into" ||
    say "$tag: the cluster may be left: lab/cluster/down.sh $name"
}
# leave: the one way out of a run. It says which step failed and removes what the run made.
leave() {
  local status=$? shown=1
  trap '' HUP INT QUIT TERM
  echo >/dev/null # takes a step's message that could not be written: see say
  exec 2>&3 # a step that failed leaves its log in place of our stderr
  : >"$logs/leaving" || true # from here on no more signals are sent to us
  if [ "$status" -ne 0 ] && [ -n "$doing" ]; then
    if [ "$status" -eq 143 ]; then say "$tag: stopped by a signal while $doing"; else
      say "$tag: failed: $doing"
      if [ "$doing" = "the steps of the row" ]; then shown=""; fi # the log of the client speaks of the cluster
      if [ -n "$shown" ]; then
        say "The end of ${log#"$ROOT"/}:"
        tail -n 15 "$log" >&2 || true
      else
        say "The log is ${log#"$ROOT"/}"
        # An old client says this and ends. The line holds the name of a flag of ours and nothing else.
        grep -a -m 1 -xE 'flag provided but not defined: -[a-z]+' "$log" >&2 2>/dev/null || true
      fi
    fi
  fi
  [ -z "$made" ] || remove_cluster
  exit "$status"
}

# one ROW:VARIANT ID PORT: the whole of one run. Progress goes to stderr, the verdict to stdout.
one() {
  local row=${1%:*} variant=${1#*:} id=$2 port=$3 # the ID says row, variant and which repeat
  tag=row$row-$variant name=r${id#row} made="" doing="" log=""
  node=em1-$name-control-plane nodedir=$LAB/cluster-$name/node
  raw=$LAB/cluster-raw/$id logs=$LAB/cluster-raw/$id.logs
  local dest=.lab/cluster-runs/$id file=.lab/cluster-verdicts/$id.json said status=0
  mkdir -p "$raw/a" "$raw/b" "$logs"
  exec 3>&2
  trap leave EXIT
  trap 'trap "" HUP INT QUIT TERM; exit 143' HUP INT QUIT TERM

  step "run A" run_a
  made=1 # up.sh removes its own after a failure, and down.sh looks again
  step "the cluster" start_cluster
  step "asking the versions" write_want
  step "the alerts" "$ROOT/lab/cluster/alerts.sh" start "$name"
  step "the steps of the row" steps_of_row
  step "stopping the alerts" "$ROOT/lab/cluster/alerts.sh" stop "$name"
  step "the end of the run" end_of_run
  step "taking the cluster down" take_down # a run counts only when down.sh ended with 0
  step "collecting" collect

  doing=judging log=$logs/judging.log
  said=$("$bin/verdict" run -o "$file" "$dest" 2>"$log") || status=$?
  [ -f "$file" ] || exit 1 # no verdict was given
  doing="" # a refusal is an answer and no failed step
  echo "$said"
  echo "$tag: the run is in $dest"
  rm -rf "${raw:?}" "${LAB:?}/cluster-${name:?}" "${LAB:?}/ca-${name:?}"
  exit "$status"
}

usage="usage: lab/cluster/run.sh ROW:VARIANT..., as in lab/cluster/run.sh 4:break 4:twin, or make cluster ROW=4"
[ $# -gt 0 ] || refuse "$usage"
# All of them before anything starts.
seen=" "
for pair in "$@"; do
  [[ $pair =~ ^[1457]:(break|twin|clean)$ ]] || refuse "$pair: want ROW:VARIANT, row 1, 4, 5 or 7 and break, twin or clean"
  [[ $seen != *" $pair "* ]] || refuse "$pair is there twice"
  seen="$seen$pair "
done
port=${PORT_BASE:-17500}
[ $((port + 4 * $# - 1)) -le 65535 ] || refuse "PORT_BASE $port: there are no four ports for each of $# runs"
# What is left in the shell would change what runs, or plant a file into the node.
unset ETCD_PORT ETCD_PEER_PORT MINUS_PORT API_PORT RUN_NAME RUN_ID MINUS_FLAGS MINUS_BIN CLUSTER_BIN \
  CLUSTER_FILES COMPACTION ALERTS_SECONDS KIND_EXPERIMENTAL_DOCKER_NETWORK
# Some of what the runs call may not be in this checkout. Say it before run A and the cluster.
need=lab/cluster/alerts.sh
[[ " $* " != *" 7:"* ]] || need="$need lab/cluster/etcd.sh"
for file in $need; do [ -f "$ROOT/$file" ] || fail "$file is not there: these runs need it"; done
# The judge wants 20 minutes or more for the first. 22, because one alert about a rollout that stands
# still fires 19.5 to 20.5 minutes after the change (docs/PRD.md), and luck is not to decide that.
minutes=22,5,5 quick=${CLUSTER_QUICK:-}
[ -z "$quick" ] || minutes=4,4,4

# What the machine must have, before anything starts. 4 GiB for each run side by side and 10 GB of
# disk are our own margins, not measurements.
memory=$(docker info -f '{{.MemTotal}}') && [[ $memory =~ ^[1-9][0-9]*$ ]] ||
  fail "Docker does not answer: start it (on a Mac: colima start) and try again"
[ "$memory" -ge $((4 * $# * 1024 * 1024 * 1024)) ] ||
  fail "Docker has $((memory / 1024 / 1024)) MiB of memory: $# runs side by side want 4 GiB each"
disk=$(df -Pk "$ROOT" | awk 'NR == 2 { print $4 }')
[ "$disk" -ge $((10 * 1000 * 1000)) ] || fail "$((disk / 1000 / 1000)) GB of disk are free: want 10 GB"
echo "machine: Docker has $((memory / 1024 / 1024)) MiB of memory, $((disk / 1000 / 1000)) GB of disk are free"
# 5 minutes beside the three steps: docs/milestones/3.md has 37 minutes for a run with 32 of steps.
echo "runs ($*), side by side: about $((${minutes//,/+} + 5)) minutes"
note() { [ -z "$quick" ] || echo "A quick run: 4 minutes for each step. It does not count and is not evidence."; }
note

cd "$ROOT" # so that the verdict names folders from here, without a home path
mkdir -p "$LAB/cluster-raw" "$LAB/cluster-verdicts"
bin=$(mktemp -d "$LAB/cluster-bin.XXXXXX")
trap 'rm -rf "${bin:?}"' EXIT
pids=() interrupted=0
stop() { interrupted=1; }
trap stop HUP INT QUIT TERM
# A reader that goes away, as "head" does, must fail our next message and not kill us. Each run is a
# subshell, and bash 3.2 does not run its trap on EXIT when SIGPIPE kills it and this script has a trap
# on EXIT too, as above: the run would leave its cluster. The runs inherit this.
trap '' PIPE
"$ROOT/lab/fetch.sh" envtest # once, not once for each run
"$ROOT/lab/fetch.sh" kind
go build -o "$bin/" ./cmd/judge ./cmd/verdict
go build -o "$bin/minus" ./cmd/minus
[[ $(go version -m "$bin/minus") == *vcs.modified=false* ]] ||
  echo "These programs carry no clean commit (Go leaves it out in a linked worktree). verdict agree will refuse these runs."
arch=$(docker version -f '{{.Server.Arch}}')
env CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$bin/clusterrun" ./cmd/clusterrun

# Each run is at the head of its own process group, as in lab/rows.sh, so that a signal to this script
# reaches all that the run has started.
ids=() i=0
for pair in "$@"; do
  [ "$interrupted" -eq 0 ] || break
  ids[i]=row${pair%:*}-${pair#*:}-$(openssl rand -hex 6)
  set -m
  (one "$pair" "${ids[i]}" $((port + 4 * i))) >"$bin/printed-$i" &
  pids+=($!)
  set +m
  i=$((i + 1))
done
# Every run that still goes on gets the signal, not only one: a run that is not told would go on to its
# verdict. A signal can be missed by a shell that is just starting its next program, so it is sent
# again, until the run says that it is leaving: from then on it must not be hit.
running=1
while [ -n "$running" ]; do
  running=""
  for i in ${pids[@]+"${!pids[@]}"}; do
    kill -0 "${pids[i]}" 2>/dev/null || continue
    running=1
    [ "$interrupted" -eq 0 ] || [ -e "$LAB/cluster-raw/${ids[i]}.logs/leaving" ] ||
      kill -TERM -- "-${pids[i]}" 2>/dev/null || true
  done
  [ -z "$running" ] || sleep 0.5 || true # Ctrl-C ends the sleep too
done
failed=0
for i in ${pids[@]+"${!pids[@]}"}; do
  status=0
  wait "${pids[i]}" || status=$?
  [ "$status" -eq 0 ] || failed=1
  [ ! -s "$bin/printed-$i" ] || { echo; cat "$bin/printed-$i"; }
done
echo
note
if [ "$interrupted" -ne 0 ]; then
  echo "lab/cluster/run.sh: stopped by a signal, nothing collected from unfinished runs, files are in .lab/cluster-raw" >&2
  exit 130
fi
exit "$failed"
