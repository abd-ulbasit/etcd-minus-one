# shellcheck shell=bash
# The part of lab/test-alerts.sh without Docker. Sourced by it, which has T, bad, exits and caught.
#
# It exists for what a real run cannot be made to do at will: a second container that does not start,
# and containers of another folder under our names. If it were wrong, these would pass unseen.
# shellcheck disable=SC2154 # the variables are those of lab/test-alerts.sh

CL=$T/cl
export CL
mkdir -p "$T/stand"
# In the stand-in a container is a file in $CL with its name: its label, then its mount at /em1.
cat >"$T/stand/docker" <<'END'
#!/usr/bin/env bash
last=${!#}
case $1 in
  ps) for f in "$CL"/em1-*; do
      [ ! -e "$f" ] || [ "label=$(head -n 1 "$f")" != "$last" ] || basename "$f"
    done ;;
  inspect) [ -e "$CL/$last" ] || exit 1
    case "$*" in *State.Running*) echo true ;; *) sed -n 2p "$CL/$last" ;; esac ;;
  run) shift
    while [ $# -gt 0 ]; do
      case $1 in
        --name) name=$2 ;;
        --label) label=$2 ;;
        -v) [[ $2 != *:/em1:ro ]] || bind=$2 ;;
      esac
      shift
    done
    [ ! -e "$CL/$name" ] || { echo "Conflict. The container name is already in use" >&2; exit 125; }
    printf '%s\n%s\n' "$label" "$bind" >"$CL/$name"
    # As Docker may: the container is made, and does not start.
    [ ! -e "$CL/slow-$name" ] || { : >"$CL/at-slow"; exec /bin/sleep 20; }
    [ ! -e "$CL/fail-$name" ] || { echo "cannot start $name" >&2; exit 125; } ;;
  rm) rm -f "$CL/$last" ;;
  exec) case "$*" in
      *kubeadm*) echo "a key" ;;
      *) [ ! -e "$CL/nodata" ] && echo '{"status":"success","data":{"result":[{}]}}' ||
        echo '{"status":"success","data":{"result":[]}}' ;;
    esac ;;
esac
END
printf '#!/bin/sh\nexec /bin/sleep 0.1\n' >"$T/stand/sleep"
chmod +x "$T/stand/docker" "$T/stand/sleep"
export PATH=$T/stand:$PATH

# world: a fresh copy of lab/, with a cluster "q" of this copy.
world() {
  rm -rf "${T:?}/tree" "$CL" && mkdir -p "$T/tree" "$CL"
  cp -R "$ROOT/lab" "$T/tree/lab"
  TREE=$(cd -P "$T/tree" && pwd)
  printf 'x\n%s\n' "$TREE/.lab/cluster-q/node:/em1" >"$CL/em1-q-control-plane"
  alerts=$TREE/lab/cluster/alerts.sh
  D=$TREE/.lab/cluster-q/alerts
}
# theirs NAME: a container under our name and label that mounts the folder of another checkout.
theirs() { printf 'em1.alerts=em1-q\n/elsewhere/config:/em1:ro\n' >"$CL/$1"; }
nothing_of_q() {
  [ ! -e "$CL/em1-q-ksm" ] && [ ! -e "$CL/em1-q-prometheus" ] || bad "a container of q is left"
  [ ! -e "$D/kubeconfig" ] && [ ! -e "$D/kubelet" ] || bad "a key is left"
  [ ! -e "$TREE/.lab/cluster-q.alerts.lock" ] || bad "the lock is left"
}
rights() { # the key: nobody but its owner may read it, or look into its folder
  [[ $(ls -l "$D/kubeconfig") == -rw-------* && $(ls -ld "$D") == drwx------* ]] ||
    bad "the rights of the key are wider: $(ls -ld "$D" "$D/kubeconfig")"
}

world
exits 2 "usage" "$alerts" start
exits 2 "usage" "$alerts" stop a b
exits 2 "usage" "$alerts" ask q
exits 2 "cluster name" "$alerts" start ../x
exits 1 "no cluster em1-n of this folder" "$alerts" start n
[ ! -e "$TREE/.lab/cluster-n.alerts.lock" ] || bad "a refused start left a lock"
printf 'x\n/elsewhere/node:/em1\n' >"$CL/em1-far-control-plane"
exits 1 "no cluster em1-far of this folder" "$alerts" start far

# Started, stopped, and nothing is left: not the lock either, so it can start again.
started_and_stopped() {
  exits 0 "^alerts: em1-q-prometheus" "$alerts" start q
  exits 0 "^alerts: none" "$alerts" stop q
  nothing_of_q
}
started_and_stopped
cp "$TREE/lab/cluster/alerts.sh" "$T/alerts.whole"
# shellcheck disable=SC2016 # lines of alerts.sh
sed 's|  rm -rf "$dir/kubeconfig" "$dir/kubelet" "$lock"$|  rm -rf "$dir/kubeconfig" "$dir/kubelet"|' "$T/alerts.whole" >"$alerts"
caught "the lock is left" started_and_stopped
cp "$T/alerts.whole" "$alerts"
"$alerts" stop q >/dev/null

# Every name is put into Prometheus' file: kube-state-metrics stands there once for each of its ports.
names_filled_in() {
  exits 0 "^alerts: em1-q-prometheus" "$alerts" start q
  ! grep -E '@[A-Z]+@' "$D/config/prometheus.yml" || bad "a name was not put in"
  "$alerts" stop q >/dev/null
}
names_filled_in
# shellcheck disable=SC2016 # a line of alerts.sh
sed 's|s/@KSM@/$ksm/g|s/@KSM@/$ksm/|' "$T/alerts.whole" >"$alerts"
caught "a name was not put in" names_filled_in
cp "$T/alerts.whole" "$alerts"
"$alerts" stop q >/dev/null # the planted run ended before its own stop

exits 0 "^alerts: em1-q-prometheus" "$alerts" start q
[ -e "$CL/em1-q-ksm" ] && [ -e "$CL/em1-q-prometheus" ] || bad "start did not leave both running"
rights
chmod 644 "$D/kubeconfig"
caught "rights of the key are wider" rights
caught "a container of q is left" nothing_of_q
exits 1 "the name q is in use" "$alerts" start q
rm "$TREE/.lab/cluster-q.alerts.lock"
exits 1 "exist already" "$alerts" start q
[ -e "$CL/em1-q-ksm" ] || bad "a refused start removed the first one"
exits 0 "^alerts: none" "$alerts" stop q
nothing_of_q

# The second does not start: the first goes too, and so does the key.
: >"$CL/fail-em1-q-prometheus"
exits 125 "cannot start em1-q-prometheus" "$alerts" start q
nothing_of_q
rm "$CL/fail-em1-q-prometheus"

# A stop signal to the script alone, not to its group, while the second container starts. It must not
# wait for Docker: the stand-in holds it for 20 s.
stopped_at_once() {
  local pid status=0 end from
  rm -f "$CL/at-slow"
  : >"$CL/slow-em1-q-prometheus"
  "$alerts" start q >"$T/out" 2>&1 &
  pid=$!
  end=$((SECONDS + 30))
  until [ -e "$CL/at-slow" ]; do
    if [ "$SECONDS" -ge "$end" ] || ! kill -0 "$pid"; then bad "start never got to the slow container"; fi
    /bin/sleep 0.05
  done
  exits 1 "still runs" "$alerts" stop q
  from=$SECONDS
  kill -TERM "$pid"
  wait "$pid" || status=$?
  [ "$status" -eq 143 ] || { cat "$T/out" >&2; bad "a start that got SIGTERM ended with $status"; }
  [ $((SECONDS - from)) -lt 10 ] || bad "a start that got SIGTERM waited for Docker"
  rm "$CL/slow-em1-q-prometheus"
  nothing_of_q
}
stopped_at_once
sed 's/^run docker run/docker run/' "$T/alerts.whole" >"$alerts"
caught "waited for Docker" stopped_at_once
cp "$T/alerts.whole" "$alerts"
rm -f "$CL/slow-em1-q-prometheus" "$CL"/em1-q-ksm "$CL"/em1-q-prometheus

# No data: it gives up at its limit, and leaves nothing.
: >"$CL/nodata"
exits 1 "no data about Pods" env ALERTS_SECONDS=1 "$alerts" start q
nothing_of_q
rm "$CL/nodata"

# Another folder's containers under our names are refused and left alone.
for name in em1-q-ksm em1-q-prometheus; do
  theirs "$name"
  exits 1 "exist already" "$alerts" start q
  exits 1 "did not make: left alone" "$alerts" stop q
  [ -e "$CL/$name" ] || bad "stop removed $name of another folder"
  rm "$CL/$name"
done
# The same stop, but with the check of common.sh taking every container for its own.
sed 's/^  return 1$/  return 0/' "$ROOT/lab/cluster/common.sh" >"$TREE/lab/cluster/common.sh"
theirs em1-q-ksm
left_alone() {
  "$alerts" stop q >/dev/null 2>&1 || true
  [ -e "$CL/em1-q-ksm" ] || bad "stop removed a container that this folder did not make"
}
caught "did not make" left_alone
