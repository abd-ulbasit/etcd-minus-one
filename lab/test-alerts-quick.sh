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
    all=$*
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
    echo "$all" >"$CL.args-$name"
    # As Docker may: the container is made, and does not start.
    [ ! -e "$CL/slow-$name" ] || { : >"$CL/at-slow"; exec /bin/sleep 20; }
    [ ! -e "$CL/fail-$name" ] || { echo "cannot start $name" >&2; exit 125; } ;;
  rm) rm -f "$CL/$last" ;;
  exec) # make_user of alerts.sh runs here as it is, with stand-ins for the two programs that it asks
    [ "$3" != sh ] || { shift 2; PATH=$CL.node:$PATH exec "$@"; }
    case "$*" in
      *) # the question to Prometheus, with both containers there: a reader may leave here
        [ -z "${LEAVES:-}" ] || [ -e "${LEAVES%leave}left" ] || "$LEAVES"
        [ ! -e "$CL/nodata" ] && echo '{"status":"success","data":{"result":[{}]}}' ||
        echo '{"status":"success","data":{"result":[]}}' ;;
    esac ;;
esac
END
mkdir -p "$CL.node"
# The key in a kubeconfig and in a certificate says whose it is, and that it must not be printed.
cat >"$CL.node/kubeadm" <<'END'
#!/usr/bin/env bash
while [ "$1" != --client-name ]; do shift; done
echo "SECRET-KEY of $2"
END
cat >"$CL.node/kubectl" <<'END'
#!/usr/bin/env bash
case "$*" in
  apply*) cat >/dev/null ;;
  *"config view"*) base64 <"$2" ;;
esac
END
chmod +x "$CL.node/kubeadm" "$CL.node/kubectl"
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

# What start makes: each program has its own user with its own key, no key is printed or put into the
# folder that both containers see, and what kube-state-metrics may do is what it is asked to do.
kinds() { tr -d ' ' | tr ',' '\n' | LC_ALL=C sort; }
started_rightly() {
  local role asked
  exits 0 "^alerts: em1-q-prometheus" "$alerts" start q
  ! grep -q SECRET-KEY "$T/out" || bad "start printed a key"
  ! grep -rq SECRET-KEY "$D/config" || bad "a key is in config/, where stop leaves it"
  grep -qx 'SECRET-KEY of kube-state-metrics' "$D/kubeconfig" || bad "the kubeconfig is not of kube-state-metrics"
  grep -qx 'SECRET-KEY of em1-prometheus-kubelet' "$D/kubelet/kubelet.pem" || bad "the certificate is not of em1-prometheus-kubelet"
  # The first ClusterRole of users.yaml is that of kube-state-metrics.
  role=$(awk '/^---$/ { exit } /resources:/' "$TREE/lab/cluster/users.yaml" | sed 's/.*resources: \[//; s/\].*//' | tr '\n' ',')
  asked=$(tr ' ' '\n' <"$CL.args-em1-q-ksm" | sed -n 's/^--resources=//p')
  ! grep -qx secrets <<<"$(kinds <<<"$role")" || bad "the user of kube-state-metrics may read Secrets"
  [ "$(kinds <<<"$role" | grep .)" = "$(kinds <<<"$asked")" ] ||
    bad "--resources and users.yaml name other kinds: $asked against $role"
  [ "$(grep -c '_interval: 30s$' "$D/config/prometheus.yml")" = 2 ] &&
    [ "$(grep -c interval "$D/config/prometheus.yml")" = 2 ] || bad "Prometheus does not scrape and evaluate every 30s"
  "$alerts" stop q >/dev/null
}
started_rightly
# planted TEXT FILE SED: with that change in FILE, started_rightly fails and says TEXT.
planted() {
  local file=$TREE/lab/cluster/$2
  cp "$file" "$T/whole"
  sed "$3" "$T/whole" >"$file"
  ! cmp -s "$file" "$T/whole" || bad "could not plant in $2: $3"
  caught "$1" started_rightly
  cp "$T/whole" "$file"
  "$alerts" stop q >/dev/null # the planted run ended before its own stop
}
planted "may read Secrets" users.yaml 's/resources: \[pods,/resources: [secrets, pods,/'
planted "name other kinds" alerts.sh 's/,resourcequotas / /'
planted "is not of em1-prometheus-kubelet" alerts.sh 's/name=em1-prometheus-kubelet$/name=kube-state-metrics/'
# shellcheck disable=SC2016 # lines of alerts.sh
planted "a key is in config/" alerts.sh 's|^chmod 644 "$dir/kubelet/kubelet.pem"$|&; cp "$dir/kubeconfig" "$dir/config/"|'
# shellcheck disable=SC2016
planted "start printed a key" alerts.sh 's|^chmod 644 "$dir/kubelet/kubelet.pem"$|&; cat "$dir/kubelet/kubelet.pem"|'
planted "every 30s" prometheus.yml 's/_interval: 30s$/_interval: 60s/'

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

# A message that nobody can read must not end the clean-up of a start that failed. DEFAULT: the write
# ends the script with SIGPIPE. IGNORE: the write fails, as on a closed terminal. The reader of a
# "stop" leaves before it. That of a "start" leaves from the stand-in for Docker, when both containers
# are there: before, bash 3.2 can lose a program to its own "child setpgid" that nobody reads.
# REMOVE_SECONDS: with a plant the removal may never see that all is gone, and would try for 120 s.
unread() { # DEFAULT or IGNORE, start or stop
  local got=0
  rm -f "$T/nobody" "$T/left" && mkfifo "$T/nobody"
  # Not our child, so that it is gone, and not a zombie, as soon as it is killed.
  (/bin/cat "$T/nobody" >/dev/null 2>&1 &
    echo $! >"$T/reader")
  # shellcheck disable=SC2016 # the stand-in expands it
  printf '#!/bin/sh\nread -r pid <"%s"\nkill "$pid"\nwhile kill -0 "$pid" 2>/dev/null; do /bin/sleep 0.05; done\n: >"%s"\n' \
    "$T/reader" "$T/left" >"$T/leave" && chmod +x "$T/leave"
  # perl sets what SIGPIPE does: a runner of GitHub may hand it down ignored, which bash cannot undo.
  # shellcheck disable=SC2016 # perl expands it
  (exec 9>"$T/nobody"
    [ "$2" = start ] || "$T/leave"
    exec perl -e '$SIG{PIPE} = shift; exec @ARGV' "$1" env LEAVES="$T/leave" ALERTS_SECONDS=1 REMOVE_SECONDS=10 \
      "$alerts" "$2" q >&9 2>&9) || got=$?
  [ -e "$T/left" ] || bad "the reader never left: $*"
  return "$got"
}
unread_ends_clean() { # DEFAULT or IGNORE
  : >"$CL/nodata"
  ! unread "$1" start || bad "a start without data passed"
  rm "$CL/nodata"
  nothing_of_q
}
# A start whose last line nobody reads fails, and then nothing of it may be left.
unread_start() { # DEFAULT or IGNORE
  ! unread "$1" start || bad "a start that could not say so passed"
  nothing_of_q
}
# A stop whose last line nobody reads has done its work, and says so by its status.
unread_stop() { # DEFAULT or IGNORE
  local got=0
  "$alerts" start q >/dev/null || bad "the start before the stop failed" # "&&" below turns set -e off
  unread "$1" stop || got=$?
  nothing_of_q
  [ "$got" -eq 0 ] || bad "a stop whose last line nobody read ended with $got"
}
for way in DEFAULT IGNORE; do
  unread_ends_clean "$way"
  unread_start "$way"
  unread_stop "$way"
done
# A docker that warns at each call. Its client is a Go program, which dies of SIGPIPE at a message on
# stderr that nobody reads, also where SIGPIPE was ignored: a clean-up must not lose its work to that.
mkdir -p "$T/warns"
# shellcheck disable=SC2016 # that is perl
printf '#!/bin/bash\n%s || exit 141\nexec "%s" "$@"\n' \
  "/usr/bin/perl -e '\$SIG{PIPE} = q(DEFAULT); \$| = 1; print STDERR qq(WARNING\\n)'" "$T/stand/docker" >"$T/warns/docker"
chmod +x "$T/warns/docker"
for way in DEFAULT IGNORE; do
  (PATH=$T/warns:$PATH && unread_stop "$way" && unread_ends_clean "$way" && echo "a docker that warns, $way: all gone")
done
# planted_unread WAY SED [CHECK] [TEXT]: with that change in alerts.sh, the check of WAY fails.
planted_unread() {
  cp "$alerts" "$T/whole"
  sed "$2" "$T/whole" >"$alerts"
  ! cmp -s "$alerts" "$T/whole" || bad "could not plant: $2"
  caught "${4:-is left}" "${3:-unread_ends_clean}" "$1"
  cp "$T/whole" "$alerts"
  rm -f "$CL/nodata"
  "$alerts" stop q >/dev/null
}
for way in DEFAULT IGNORE; do
  # "done_" set before the last line of start, and the last line of stop that may fail the stop.
  planted_unread "$way" 's/^echo "alerts: .prom has data/done_=1; &/' unread_start
  planted_unread "$way" 's/ is left" || true .*/ is left"/' unread_stop "nobody read ended with 1"
done
# In the clean-up: a message that does not go through "say", and a "say" where SIGPIPE is not ignored.
for way in DEFAULT IGNORE; do planted_unread "$way" 's/^  stop_child$/&; echo note >\&2/'; done
planted_unread DEFAULT "s/^  trap '' PIPE; echo/  echo/; s/^  stop_child\$/&; say note/"
# A message of "stop" before its removal that does not go through "say".
for way in DEFAULT IGNORE; do planted_unread "$way" 's/^  found=.(ask containers)/  echo note >\&2; &/' unread_stop; done
# This one shows only with an old bash, as on a Mac (3.2): a newer one does not hand what it could not
# write to the next $(...).
[ "${BASH_VERSINFO[0]}" -ge 4 ] || planted_unread IGNORE "s/^\(  trap '' PIPE\); echo >.dev.null/\1/"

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
