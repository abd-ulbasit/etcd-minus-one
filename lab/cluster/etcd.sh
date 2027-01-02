#!/usr/bin/env bash
# Stop the etcd of the node, copy its folder or put a copy back, and start it again. It runs in the
# node, where cmd/clusterrun calls it for row 7.
# Usage: etcd.sh copy | put-back old | put-back now
# "copy" keeps a copy of the folder. "put-back old" puts that copy in place. "put-back now" makes a
# new copy and puts that one in place, so that nothing is lost. The kubelet runs etcd from a
# manifest: without it etcd is stopped, and with it back etcd starts again.
#
# It exists so that row 7 can stop etcd in a cluster. If it were wrong, the folder of a running etcd
# could be copied, the wrong copy could be put back, or etcd could stay away.
set -euo pipefail

node=${EM1_NODE:-}  # only the test sets it, and EM1_WAIT
limit=${EM1_WAIT:-60}
manifest=$node/etc/kubernetes/manifests/etcd.yaml
away=$node/etc/kubernetes/etcd.yaml.away
data=$node/var/lib/etcd
copy=$node/var/lib/em1-etcd-copy         # of "copy"
copy_now=$node/var/lib/em1-etcd-now      # of "put-back now"
replaced=$node/var/lib/em1-etcd-replaced # the folder that a copy took the place of

fail() { echo "etcd.sh: $1" >&2; exit 1; }

# What can be refused is refused before etcd is stopped.
case $* in
  copy) [ ! -e "$copy" ] || fail "there is a copy already" ;;
  "put-back old") [ -d "$copy" ] || fail "there is no copy to put back" ;;
  "put-back now") [ ! -e "$copy_now" ] || fail "there is a copy of now already" ;;
  *) fail "usage: etcd.sh copy | put-back old | put-back now" ;;
esac
[ "$*" = copy ] || [ ! -e "$replaced" ] || fail "a copy was put back already"
[ -e "$manifest" ] || fail "there is no manifest of etcd"

# The manifest goes back when the script ends, also after a failure or one signal, and only with a
# whole folder there: a signal can come after the folder was moved away and before the copy has its
# name. A kill leaves the manifest away. The client kills after 3 minutes, and the run then ends.
back() {
  [ -e "$data" ] || [ ! -e "$replaced" ] || mv "$replaced" "$data"
  [ ! -e "$away" ] || mv "$away" "$manifest"
}
trap back EXIT
trap 'exit 143' HUP INT TERM
mv "$manifest" "$away"

# The kubelet asks etcd to end and gives it time. Until the container is gone it may still write, and
# a kill at once would leave writes without an answer.
end=$((SECONDS + limit))
while :; do
  running=$(crictl --timeout 10s ps -q --name '^etcd$')
  [ -n "$running" ] || break
  [ "$SECONDS" -lt "$end" ] || fail "etcd still runs $limit seconds after its manifest was taken away"
  sleep 1
done

# replace FROM TO: TO becomes a copy of FROM. It is made under another name and moved into place, so
# that a copy that failed half way never looks whole, and etcd never starts on one.
replace() {
  rm -rf "${2:?}.partial"
  cp -a "$1" "$2.partial"
  [ "$2" != "$data" ] || mv "$data" "$replaced"
  mv "$2.partial" "$2"
}
case $* in
  copy) replace "$data" "$copy" ;;
  "put-back old") replace "$copy" "$data" ;;
  "put-back now")
    replace "$data" "$copy_now"
    replace "$copy_now" "$data"
    ;;
esac
