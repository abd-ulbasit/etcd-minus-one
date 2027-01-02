# shellcheck shell=bash
# What a run leaves and says when it ends early, and what it asks for before it starts, for
# lab/test-cluster-run.sh, which sources this.
#
# It exists because a run that ends early is when a cluster stays behind. If run.sh were wrong here,
# one would stay, or nobody would know why a run ended.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster-run.sh

# A cluster that could not be removed is said, with the command that removes it.
down_left() {
  ends 1 FAIL=down-left "$run" 4:break
  said "the cluster may be left: lab/cluster/down.sh r4-break-"
}
down_left
rm -f "$W"/cluster-*

# The alerts go before the node, on the way out too.
way_out() {
  fails client "the steps of the row"
  [[ $(calls 4:break) == *"client alerts-stop down " ]] || bad "on the way out: $(calls 4:break)"
}
way_out

# Logs that cannot be written: the cluster and the alerts still go.
logs_blocked() {
  ends 1 FAIL=logs-blocked "$run" 4:break
  nothing_left
}
logs_blocked

# An old client: its one line about the flag is shown, and nothing else of its log.
old_client() {
  ends 1 FAIL=old-client "$run" 4:break
  said "^flag provided but not defined: -variant$"
  silent "SECRET|Usage of clusterrun"
  nothing_left
}
old_client

# A file that is not there is named before anything starts.
# without FILE ROW:VARIANT...
without() {
  local file=$1 status=0
  shift
  mv "$TREE/$file" "$T/moved"
  in_tree "$run" "$@" || status=$?
  mv "$T/moved" "$TREE/$file"
  [ "$status" -eq 1 ] || { cat "$T/out" >&2; bad "exit $status, want 1 without $file"; }
  said "$file is not there"
  [ ! -e "$W/calls" ] || bad "without $file something was started"
}
without lab/cluster/alerts.sh 4:break
without lab/cluster/etcd.sh 4:break 7:clean
needs_no_etcd() { # only row 7 stops etcd
  mv "$TREE/lab/cluster/etcd.sh" "$T/moved"
  in_tree "$run" 4:clean || { mv "$T/moved" "$TREE/lab/cluster/etcd.sh"; cat "$T/out" >&2; bad "row 4 wants etcd.sh"; }
  mv "$T/moved" "$TREE/lab/cluster/etcd.sh"
}
needs_no_etcd

# shellcheck disable=SC2016 # lines of run.sh
wayout_plants() {
  broken 's/|| grep -q "^down: no cluster"/|| true ||/' "does not say" down_left
  # The two exchanged: each command is two lines.
  broken '/alerts.sh" stop "$name" >>"$into"/{N;h;d;};/down.sh" "$name" >>"$into"/{N;G;}' "on the way out" way_out
  broken 's/>"$logs\/leaving" || true #/>"$logs\/leaving" #/' "left behind" logs_blocked
  broken 's/|| into=\/dev\/null #/|| true #/' "left behind" logs_blocked
  broken 's/^        grep -a -m 1 -xE .*$/        :/' "does not say: .flag provided" old_client
  broken 's/^        grep -a -m 1 -xE .*$/        tail -n 3 "$log" >\&2/' "the output says" old_client
  broken 's/^need=lab\/cluster\/alerts.sh$/need=""/' "exit [0-9]+, want 1|something was started|does not say" \
    without lab/cluster/alerts.sh 4:break
  broken 's/need="$need lab\/cluster\/etcd.sh"$/:/' "exit [0-9]+, want 1|something was started|does not say" \
    without lab/cluster/etcd.sh 4:break 7:clean
  broken 's/^\[\[ " $\* " != \*" 7:"\* \]\] || /true \&\& /' "row 4 wants etcd.sh" needs_no_etcd
}
