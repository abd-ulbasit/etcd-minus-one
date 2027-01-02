#!/usr/bin/env bash
# Check lab/cluster/run.sh and "make cluster", with stand-ins for Docker, Go and every program it
# calls. Usage: lab/test-cluster-run.sh. It needs no Docker. lab/test-cluster.sh quick runs it.
#
# It exists because one command makes a whole run. If it were wrong, a run could be judged under
# another row's flag, a run that went wrong on the way could pass for one that did not, a cluster
# could be left behind, or an answer about Kubernetes could reach a public log.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
# shellcheck source=lab/test-cluster-run-standins.sh
source "$ROOT/lab/test-cluster-run-standins.sh"

T=$(mktemp -d "${TMPDIR:-/tmp}/em1-run.XXXXXX")
trap 'rm -rf "$T"' EXIT
bad() { echo "lab/test-cluster-run.sh: $1" >&2; exit 1; }
said() { grep -qE -- "$1" "$T/out" || { cat "$T/out" >&2; bad "the output does not say: $1"; }; }
silent() { ! grep -qE -- "$1" "$T/out" || { cat "$T/out" >&2; bad "the output says: $1"; }; }
# caught TEXT CHECK...: a check of this test, on a planted mistake, must fail and say TEXT.
caught() {
  local text=$1
  shift
  if ("$@") >"$T/caught" 2>&1; then cat "$T/caught" >&2; bad "the planted mistake was not caught: $*"; fi
  grep -qE -- "$text" "$T/caught" || { cat "$T/caught" >&2; bad "$* fails, but does not say: $text"; }
  echo "plant caught by $1: $(grep -E -- "$text" "$T/caught" | head -n 1 | head -c 300)"
}
stand_ins

# in_tree [NAME=VALUE...] COMMAND...: in a copy that has forgotten the run before.
in_tree() {
  rm -rf "$W" "$TREE/.lab" && mkdir -p "$W"
  (cd "$TREE" && env PATH="$T/bin:$PATH" W="$W" PORT_BASE=17500 "$@") >"$T/out" 2>&1
}
ends() { # STATUS [NAME=VALUE...] COMMAND...
  local want=$1 status=0
  shift
  in_tree "$@" || status=$?
  [ "$status" -eq "$want" ] || { cat "$T/out" >&2; bad "exit $status, want $want: $*"; }
}
# nothing_left: no cluster, alerts, lock or process of a run.
nothing_left() {
  local left
  left=$(cd "$W" && find . -name 'cluster-*' -o -name 'alerts-*')
  [ -z "$left" ] || bad "left behind: $left"
  left=$(find "$TREE/.lab" -name '*.lock' 2>/dev/null)
  [ -z "$left" ] || bad "a lock is left: $left"
  ! pgrep -f "$T/" >/dev/null || bad "a process still runs: $(pgrep -lf "$T/")"
}
# calls TAG: what was called for one run, in order.
calls() { awk -v tag="$1" '$2 == tag && $1 !~ /^(port|runid|row|flags-a|flags-b|minutes|etcd-command)$/ { print $1 }' "$W/calls" | tr '\n' ' '; }
order="runA up version etcd-version alerts-start client alerts-stop ask-etcd stop-kubelet stop-apiserver \
chmod down collect verdict "

run=lab/cluster/run.sh

# --- what is asked for ---
for pair in 2:break 4:brake 4 "4:break 4:break" 9:clean; do
  # shellcheck disable=SC2086 # two words on purpose
  ends 2 "$run" $pair
  [ ! -e "$W/calls" ] || bad "$pair: something was started"
done
ends 2 "$run"
said "usage: lab/cluster/run.sh"

# --- what is there before anything starts ---
refused_early() { # TEXT NAME=VALUE...
  local text=$1
  shift
  ends 1 "$@" "$run" 4:break
  said "$text"
  [ ! -e "$W/calls" ] || bad "something was started: $(cat "$W/calls")"
}
refused_early "Docker does not answer" NO_DOCKER=1
refused_early "memory" MEM=3000000000
refused_early "10 GB" DISK=1000000
enough_for_one() { # 6 GB is enough for one run and not for two
  ends 1 MEM=6000000000 "$run" 4:break 4:twin
  said "memory"
}
enough_for_one

# --- two runs side by side ---
two() {
  ends 0 "$run" 4:break 4:twin
  local tag want dir id
  for tag in 4:break 4:twin; do
    [ "$(calls "$tag")" = "$order" ] || bad "$tag: the order of the steps is: $(calls "$tag")"
    dir=$(echo "$TREE/.lab/cluster-runs/row4-${tag#4:}-"*)
    id=${dir##*/}
    [[ $id =~ ^row4-${tag#4:}-[0-9a-f]{12}$ ]] || bad "$tag: the run ID does not say row and variant: $id"
    want="{\"row\": 4, \"variant\": \"${tag#4:}\", \"run\": \"$id\", \"cluster\": true, \"network\": \"172.18.0.0/16\","
    want="$want \"kubernetes\": \"v1.37.0\", \"etcd\": \"3.7.0\"}"
    [ "$(cat "$dir/want.json")" = "$want" ] || bad "$tag: want.json: $(cat "$dir/want.json")"
    said "cluster, row 4, ${tag#4:}: accepted, see .lab/cluster-verdicts/$id.json"
    [ -f "$dir/b/audit.jsonl.gz" ] && [ -f "$dir/b/alerts.jsonl.gz" ] || bad "$tag: the run folder is not whole"
    [[ $(gzip -dc "$dir/a/minus.jsonl.gz") == *'"part":"A"'* ]] || bad "$tag: a/ does not have the log of run A"
    [[ $(gzip -dc "$dir/b/minus.jsonl.gz") == *'"part":"B"'* ]] || bad "$tag: b/ does not have the log of run B"
    grep -q "^runid $tag $id$" "$W/calls" || bad "$tag: up.sh did not get the run ID $id"
  done
  said "about 33 minutes"
  silent "SECRET"
  silent "does not count"
  silent "no clean commit"
  [ "$(awk '$1 == "minutes" { print $3 }' "$W/calls" | sort -u)" = 20,5,5 ] || bad "a full run has other lengths"
  awk '$1 == "port" { print $3 }' "$W/calls" | sort -n | awk 'NR > 1 && $1 - p < 4 { exit 1 } { p = $1 }' ||
    bad "two runs do not have four ports each"
  [ -z "$(find "$TREE/.lab" -name 'cluster-r4-*' -o -name 'ca-*' -o -name 'cluster-bin.*')" ] ||
    bad "folders of a good run are left"
  nothing_left
}
two

# What is left in the shell must not reach any program: each stand-in fails if it sees one.
left=()
for name in ETCD_PORT ETCD_PEER_PORT MINUS_PORT API_PORT RUN_NAME RUN_ID MINUS_FLAGS MINUS_BIN CLUSTER_BIN \
  CLUSTER_FILES COMPACTION ALERTS_SECONDS KIND_EXPERIMENTAL_DOCKER_NETWORK; do
  left+=("$name=LEFT")
done
cleaned() { ends 0 "${left[@]}" "$run" 4:clean; }
cleaned
dirty() {
  ends 0 DIRTY=1 "$run" 4:break
  said "These programs carry no clean commit .*verdict agree will refuse these runs"
  awk '/no clean commit/ { warned = 1 } /run A started/ { exit !warned }' "$T/out" || bad "warned only after run A began"
}
dirty

ends 0 CLUSTER_QUICK=1 "$run" 4:clean
said "does not count"
said "about 15 minutes"
grep -q "^minutes 4:clean 4,4,4$" "$W/calls" || bad "a quick run does not have 4 minutes for each step"

# --- the flags of all four rows, in both runs ---
all=()
for row in 1 4 5 7; do all+=("$row:break" "$row:twin" "$row:clean"); done
ends 0 MEM=100000000000 "$run" "${all[@]}"
flags() { # ROW:VARIANT FLAGS
  local said_a said_b
  grep -q "^row $1 ${1%:*}$" "$W/calls" || bad "$1: the client did not get -row ${1%:*}"
  said_a=$(sed -n "s/^flags-a $1 //p" "$W/calls")
  said_b=$(sed -n "s/^flags-b $1 //p" "$W/calls")
  [ "$said_a" = "$2" ] && [ "$said_b" = "$2" ] || bad "$1: run A had '$said_a', run B '$said_b', want '$2'"
}
go=/registry/configmaps/default/go
one="-skip-change=UPDATE:/registry/pods/default/web-0 -after=$go"
four="-early-progress=CREATE:/registry/configmaps/default/ghost"
five="-drop-condition=UPDATE:/registry/deployments/default/web -after=$go"
flags 1:break "$one"; flags 1:twin "$one -late=2s"; flags 1:clean ""
flags 4:break "$four"; flags 4:twin "$four -late=2s"; flags 4:clean ""
flags 5:break "$five"; flags 5:twin "$five -late=2s"; flags 5:clean ""
flags 7:break ""; flags 7:twin ""; flags 7:clean ""
[ "$(awk '$1 == "etcd-command" { print $2 }' "$W/calls" | sort | tr '\n' ' ')" = "7:break 7:twin " ] ||
  bad "not only the break and twin of row 7 stop etcd in run A"
nothing_left

# --- a step fails ---
# fails STEP TEXT: status 1, the step is named, no verdict, nothing is left.
fails() {
  ends 1 FAIL="$1" "$run" 4:break
  said "row4-break: failed: $2"
  silent "accepted"
  silent "SECRET"
  nothing_left
  [ -z "$(find "$TREE/.lab/cluster-verdicts" -type f)" ] || bad "a verdict was given after $1 failed"
}
fails runA "run A"
said "the stand-in: runA fails"
fails up "the cluster"
said "the stand-in: up fails"
silent "the stand-in: down complains"
fails version "asking the versions"
fails etcd-version "asking the versions"
fails network "asking the versions"
fails alerts-start "the alerts"
fails client "the steps of the row"
said "The log is .lab/cluster-raw/row4-break-[0-9a-f]+.logs/the-steps-of-the-row.log"
silent "the stand-in: client fails"
fails ask-etcd "the end of the run"
fails around "the end of the run"
said "not of minus"
fails stop-kubelet "the end of the run"
fails stop-apiserver "the end of the run"
fails still-there "the end of the run"
fails chmod "the end of the run"
fails down "taking the cluster down"
said "the stand-in: down complains"
fails collect "collecting"
fails verdict "judging"

# A stop of the alerts that fails: the cluster still goes, and it is said what may be left.
ends 1 FAIL=alerts-stop "$run" 4:break
said "row4-break: failed: stopping the alerts"
said "lab/cluster/alerts.sh stop r4-break-"
[ -z "$(find "$W" -name 'cluster-*')" ] || bad "the cluster is left when the alerts could not be stopped"
rm -f "$W"/alerts-*

# A refused run is no failed step: the line is shown, and the status is not 0.
ends 1 FAIL=refuse "$run" 4:break
said "cluster, row 4, break: refused"
silent "failed"
nothing_left

# One of two fails and the other goes on to its verdict.
one_of_two() {
  ends 1 FAIL=client:4:twin "$run" 4:break 4:twin
  said "cluster, row 4, break: accepted"
  said "row4-twin: failed: the steps of the row"
  [ "$(calls 4:break)" = "$order" ] || bad "the other run did not go on: $(calls 4:break)"
  nothing_left
}
one_of_two

# shellcheck source=lab/test-cluster-run-signals.sh
source "$ROOT/lab/test-cluster-run-signals.sh"
# shellcheck source=lab/test-cluster-run-wayout.sh
source "$ROOT/lab/test-cluster-run-wayout.sh"

# --- make ---
cp "$ROOT/Makefile" "$TREE/"
# shellcheck disable=SC2016 # the stand-in expands it
printf '#!/bin/sh\necho "${CLUSTER_QUICK:-full} $*" >>"$W/made"\ncase "$*" in *:"${BREAKS:-none}") exit "${WITH:-1}" ;; esac\n' \
  >"$T/stand-run.sh"
cp "$T/stand-run.sh" "$TREE/lab/cluster/run.sh"
made() { [ "$(tr '\n' ',' <"$W/made")" = "$1" ] || bad "make called: $(tr '\n' ',' <"$W/made")"; }
ends 0 CLUSTER_QUICK=1 make cluster ROW=4
made "full 4:break,full 4:twin,"
ends 0 make cluster-quick ROW=1
made "1 1:break,1 1:twin,"
ends 2 BREAKS=break make cluster ROW=4
made "full 4:break,full 4:twin,"
ends 2 BREAKS=break WITH=130 make cluster ROW=4 # a signal: the twin is not started
made "full 4:break,"
ends 2 make cluster
said "ROW="
cp "$ROOT/lab/cluster/run.sh" "$TREE/lab/cluster/run.sh"

# --- planted mistakes ---
# broken SED TEXT CHECK...: CHECK, with run.sh changed by SED, fails with TEXT.
broken() {
  local edit=$1 text=$2
  shift 2
  sed -e "$edit" "$ROOT/lab/cluster/run.sh" >"$TREE/lab/cluster/run.sh"
  ! cmp -s "$ROOT/lab/cluster/run.sh" "$TREE/lab/cluster/run.sh" || bad "could not plant: $edit"
  caught "$text" "$@"
  pkill -f "$T/" || true
  cp "$ROOT/lab/cluster/run.sh" "$TREE/lab/cluster/run.sh"
}
ends_all_flags() {
  ends 0 "$run" 1:break
  flags 1:break "$one"
}
# client_gets: the client of row 7 got all that it needs. What it misses, its log says.
client_gets() {
  in_tree "$run" 7:twin || { cat "$TREE"/.lab/cluster-raw/*.logs/the-steps-of-the-row.log >&2; bad "the client"; }
}
# shellcheck disable=SC2016 # lines of run.sh
{
  broken 's/ -variant "$variant"//' "did not get -variant" client_gets
  broken 's/ -prometheus "http:\/\/em1-$name-prometheus:9090"//' "did not get -prometheus" client_gets
  broken 's/ -rules \/em1\/rules.yaml//' "did not get the rules" client_gets
  broken 's/ "$ROOT\/lab\/cluster\/rules.yaml"//' "did not get the rules" client_gets
  broken 's/^  \[ "$row" != 7 \] || cp .*/  :/' "row 7 has no etcd.sh" client_gets
  # The flags of rows 1 and 5 exchanged. That the judge refuses such a run, only a real run shows.
  broken 's/^    1) flag=/    x) flag=/; s/^    5) flag=/    1) flag=/; s/^    x) flag=/    5) flag=/' "run A had" ends_all_flags
  broken 's/^  in_node systemctl stop kubelet$/  :/' "the order of the steps" two
  broken 's/^  others=$(source .*$/  others=""/' "the order of the steps" two
  broken 's/-after=$marker/-after=$marker-x/' "run A had" ends_all_flags
  broken 's/^  \[ -z "$made" \] || remove_cluster$/  :/' "left behind" fails client "the steps of the row"
  broken 's/alerts.sh" stop "$name" >>"$into"/alerts.sh" nothing "$name" >>"$into"/' \
    "left behind" fails client "the steps of the row"
  broken 's/shown=""; fi #/shown=1; fi #/' "the output says: SECRET|the output says: the stand-in" \
    fails client "the steps of the row"
  # The end of a run: nothing of the API server may still write, and the status of down.sh counts.
  broken 's/^  \[ -z "$left" \] || { echo "the API server still runs.*$/  :/' "exit 0, want 1" \
    fails still-there "the end of the run"
  broken 's/down.sh" "$name"$/down.sh" "$name" || true/' "exit 0, want 1" fails down "taking the cluster down"
  broken 's/^  CLUSTER_FILES COMPACTION .*$/  COMPACTION/' "exit 1, want 0" cleaned
  broken 's/ KIND_EXPERIMENTAL_DOCKER_NETWORK$//' "exit 1, want 0" cleaned
  broken 's/$((port + 4 \* i))) >/$((port + i))) >/' "four ports each" two
  broken 's/^  RUN_ID=$id "$ROOT/  "$ROOT/' "did not get the run ID" two
  broken 's/^  cp "$nodedir\/minus.jsonl" "$raw\/b\/"$/  cp "$raw\/a\/minus.jsonl" "$raw\/b\/"/' "b\/ does not have" two
  broken 's/clusterrun -row "$row"/clusterrun -row 4/' "did not get -row 1" ends_all_flags
  broken 's/$((4 \* $# \* 1024/$((4 * 1024/' "exit 0, want 1" enough_for_one
  broken 's/^  echo "These programs carry no clean commit.*$/  :/' "does not say: These programs" dirty
}
wayout_plants
signal_plants
echo "checks of lab/cluster/run.sh passed"
