# shellcheck shell=bash
# What the two tests of lab/test-alerts.sh that make clusters share. Sourced by them, with T, bad,
# alerts and NODE_IMAGE set.
#
# It exists so that both ask a node and wait in the same way. If it were wrong, a wait could pass
# without what it waits for.
# shellcheck disable=SC2154 # the variables are those of the scripts that source this

node() { docker exec "em1-$1-control-plane" "${@:2}"; } # NAME COMMAND...
kube() { node "$1" kubectl --kubeconfig /etc/kubernetes/admin.conf "${@:2}"; }
now() { date +%s; }
# wait_for SECONDS WHAT COMMAND...: until the command succeeds. In a shell of its own, so that its "bad"
# ends that try only.
wait_for() {
  local end=$((SECONDS + $1)) what=$2
  shift 2
  until ("$@") >"$T/waited" 2>&1; do
    [ "$SECONDS" -lt "$end" ] || { cat "$T/waited" >&2; bad "gave up waiting for $what"; }
    sleep 2
  done
}
restart_alerts() { # NAME FOLDER-of-its-files
  "$alerts" stop "$1" >/dev/null
  CLUSTER_FILES=$2 "$alerts" start "$1" >/dev/null
}
# shellcheck source=lab/test-alerts-measured.sh
source "$ROOT/lab/test-alerts-measured.sh"
