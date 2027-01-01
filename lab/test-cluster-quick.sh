# shellcheck shell=bash
# The part of lab/test-cluster.sh that runs up.sh and fetch.sh far into their work, with stand-ins for
# the programs that reach outside. Sourced by it, which has T, ROOT, PLATFORM, bad and caught.
#
# It exists for what no cluster shows: many starts at once on a fresh folder, a signal at the one
# moment that is hard to hit, and what bash 3.2 writes. If it were wrong, these would break on a Mac
# or on a fresh machine with nobody to see it.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster.sh

# stand NAME SCRIPT: a program of that name that runs SCRIPT, found before the real one.
stand() { printf '#!/bin/bash\n%s\n' "$2" >"$T/stand/$1" && chmod +x "$T/stand/$1"; }

# right_sums: what is downloaded has the sum that fetch.sh wants, whatever it is.
right_sums() {
  want=$(sed -n "/^  kind)/,/^  rules)/s/.*$PLATFORM) want=\([0-9a-f]*\).*/\1/p" "$ROOT/lab/fetch.sh")
  stand sha256sum "echo '$want  x'"
  stand shasum "echo '$want  x'"
}

# fresh: a copy of lab/ with nothing downloaded yet.
fresh() { rm -rf "$T/tree" && mkdir -p "$T/tree" && cp -R "$ROOT/lab" "$T/tree/lab"; }

# six: six up.sh at once on a fresh copy. All must get past the download and on to Docker.
six() {
  local n pids=()
  rm -rf "$T/tree/.lab" "$T/six" && mkdir -p "$T/six"
  for n in 1 2 3 4 5 6; do
    "$T/tree/lab/cluster/up.sh" "q$n" >"$T/six/$n" 2>&1 &
    pids+=($!)
  done
  for n in "${pids[@]}"; do wait "$n" || true; done
  [ "$(grep -c '^pull' "$T/six.calls")" -eq 6 ] ||
    bad "of six up.sh at once $(grep -c '^pull' "$T/six.calls") got to Docker: $(cat "$T/six/"* | head -n 5)"
}

kind_yaml() { # FILE FOLDER: the node's folder is written into it as it is, in one pair of quotes
  grep -qF -- "hostPath: \"$2\", containerPath: /em1}" "$1" || bad "kind.yaml does not mount $2: $(grep -m1 hostPath "$1")"
}

# log_limit_set FILE: the patch for the kubelet sets the limit of a container's log. That it reaches the
# kubelet is checked on a real cluster only.
log_limit_set() {
  grep -A1 -xF '    kind: KubeletConfiguration' "$1" | grep -qxF '    containerLogMaxSize: "1000Mi"' ||
    bad "the kubelet's patch does not set containerLogMaxSize: $1"
}

# shellcheck disable=SC2016 # the stand-ins and sed expand what stands in single quotes
quick_up() {
  local PATH=$T/stand:$PATH want dir
  export PATH
  mkdir -p "$T/stand"
  stand docker 'echo "$*" >>"'"$T"'/six.calls"; case $1 in version) echo amd64 ;; ps) ;; *) exit 1 ;; esac'
  # All six wait for each other here, so that all have seen that the folder is not there.
  # The limit is only met if one of the six never gets here, and then the check fails.
  stand curl 'echo >>"'"$T"'/curls"; for _ in $(seq 600); do [ $(wc -l <"'"$T"'/curls") -ge 6 ] && break; sleep 0.1; done
while [ "$1" != -o ]; do shift; done; echo kind >"$2"'
  right_sums
  stand go 'while [ "$1" != -o ]; do shift; done; : >"$2"'
  stand sudo 'exit 0'

  fresh
  six
  dir=$(cd -P "$T/tree" && pwd)/.lab/cluster-q1
  [ ! -e "$dir/out" ] && [ ! -e "$T/tree/.lab/kind-$KIND_VERSION-$PLATFORM/out" ] || bad "fetch.sh left a folder out/"
  kind_yaml "$dir/kind.yaml" "$dir/node"
  sed 's/hostPath: "\([^"]*\)"/hostPath: ""\1""/' "$dir/kind.yaml" >"$T/kind.planted"
  caught "kind.yaml does not mount" kind_yaml "$T/kind.planted" "$dir/node"
  log_limit_set "$dir/kind.yaml"
  sed '/containerLogMaxSize:/d' "$dir/kind.yaml" >"$T/kind.planted"
  caught "does not set containerLogMaxSize" log_limit_set "$T/kind.planted"
  sed 's/containerLogMaxSize:/containerLogMaxsize:/' "$dir/kind.yaml" >"$T/kind.planted"
  caught "does not set containerLogMaxSize" log_limit_set "$T/kind.planted"
  # The same six, with the move into place as it was, which lets only two of them through.
  sed -e 's/^why=\$(mv .*/mv "$tmp\/out" "$dest"/' -e '/^rm -rf "\$dest\/out"/d' \
    "$ROOT/lab/fetch.sh" >"$T/tree/lab/fetch.sh"
  rm "$T/six.calls" "$T/curls"
  caught "of six up.sh at once [0-5] got to Docker" six
  download_refused
  signal_at_start
  lock_of_the_test
}

# download_refused: a download with another sum is not installed, and a move that fails says why.
# shellcheck disable=SC2016 # the stand-ins and sed expand what stands in single quotes
download_refused() {
  local dest=$T/tree/.lab/kind-$KIND_VERSION-$PLATFORM
  stand curl 'while [ "$1" != -o ]; do shift; done; echo other >"$2"'
  stand sha256sum "echo 'dead  x'"
  stand shasum "echo 'dead  x'"
  refused() { # TEXT: fetch.sh fails, says TEXT, and leaves neither the tool nor its temporary folder
    local status=0
    "$T/tree/lab/fetch.sh" kind >"$T/out" 2>&1 || status=$?
    [ "$status" -eq 1 ] || bad "fetch.sh: exit $status, want 1: $(cat "$T/out")"
    said "$1"
    [ ! -e "$dest" ] && [ -z "$(find "$T/tree/.lab" -name 'fetch.*')" ] || bad "fetch.sh left what it refused"
  }
  fresh
  refused "sha256 mismatch"
  grep -v '^\[ "\$got" = "\$want" \]' "$ROOT/lab/fetch.sh" >"$T/tree/lab/fetch.sh"
  caught "exit 0, want 1" refused "sha256 mismatch"
  fresh
  right_sums
  stand mv 'case ${!#} in */kind-*) echo "stand-in mv failed" >&2; exit 1 ;; esac; exec /bin/mv "$@"'
  refused "could not move .*stand-in mv failed"
  sed 's/^why=\$(mv .*/mv "$tmp\/out" "$dest" 2>\/dev\/null || [ -d "$dest" ]/' "$ROOT/lab/fetch.sh" >"$T/tree/lab/fetch.sh"
  caught "does not say: could not move" refused "could not move .*stand-in mv failed"
  rm "$T/stand/mv"
}

# lock_of_the_test: one test at a time in a folder. On every way out the test ends what it started,
# removes its folder and gives the lock back. The copy is asked for something it does not know, so that
# without its lock it ends too and runs nothing.
# shellcheck disable=SC2016 # sed and the copy expand what stands in single quotes
lock_of_the_test() {
  local copy=$T/tree/lab/test-cluster.sh held=$T/tree/.lab/test-cluster.lock
  fresh
  mkdir -p "$T/tree/.lab" && : >"$held"
  second() { exits 1 "another lab/test-cluster.sh runs in this folder" "$copy" nonsense && [ -e "$held" ]; }
  second
  sed -i.bak '/^take_lock "\$lock"/d' "$copy"
  caught "does not say: another" second
  fresh
  left_nothing() { # STATUS TEXT: a run of the copy ends so and leaves neither its lock nor its folder
    exits "$1" "$2" "$copy" nonsense
    [ ! -e "$held" ] || bad "the test left its lock"
    [ ! -e "$T/tree/.lab/test-cluster" ] || bad "the test left its folder"
  }
  left_nothing 1 usage
  sed -i.bak '/^trap .leave \$?. EXIT$/d' "$copy"
  caught "the test left its lock" left_nothing 1 usage
  fresh # a signal as soon as the lock is taken
  sed -i.bak '/^take_lock "\$lock"/a\
kill -TERM $$' "$copy"
  left_nothing 1 usage
  fresh # and one at the start of the way out
  sed -i.bak '/^leave() {/a\
  kill -TERM $$' "$T/tree/lab/test-cluster-stop.sh"
  left_nothing 143 usage
  ways_out
}
# ways_out: a copy that starts a group which starts a group, and then fails or gets a signal. Nothing
# of it may run on.
# shellcheck disable=SC2016 # the copy expands what stands in single quotes
ways_out() {
  local copy=$T/tree/lab/test-cluster.sh held=$T/tree/.lab/test-cluster.lock pidfile=$T/tree/.lab/probe.pid
  probe() { # STUBBORN END: the inner process ignores SIGTERM if STUBBORN says so, END ends the copy
    fresh
    cat >"$T/tree/lab/probe.sh" <<END
set -m
(set -m; /bin/bash -c '$1 echo \$\$ >"\$0"; exec /bin/sleep 600' "\$LAB/probe.pid" & wait) &
set +m
until [ -s "\$LAB/probe.pid" ]; do /bin/sleep 0.05; done
$2
END
    sed -i.bak '/^case "\$\*" in$/i\
source "$ROOT/lab/probe.sh"' "$copy"
    rm -f "$pidfile"
  }
  nothing_runs_on() { # STATUS TEXT
    left_nothing "$1" "$2"
    local pid
    pid=$(cat "$pidfile")
    if ps -o stat= -p "$pid" | grep -qv '^Z'; then kill -9 "$pid"; bad "the test left a process running"; fi
  }
  probe "" 'bad "a planted failure"'
  nothing_runs_on 1 "a planted failure"
  probe "" 'echo signalled; kill -TERM $$'
  nothing_runs_on 143 signalled
  probe 'trap "" TERM;' 'echo signalled; kill -INT $$'
  sed -i.bak 's/end=$((SECONDS + 10))/end=$SECONDS/' "$T/tree/lab/test-cluster-stop.sh" # KILL at once
  grep -q 'end=$SECONDS$' "$T/tree/lab/test-cluster-stop.sh" || bad "the grace period could not be cut"
  nothing_runs_on 130 signalled
  # A ps that says nothing, as one that a signal ended: once, and then for ever ("sleep" moves the clock).
  mute() { # TIMES END
    probe "" "PATH=\$LAB/mute:\$PATH; $2"
    mkdir -p "$T/tree/.lab/mute"
    printf '#!/bin/sh\nn=$(cat "$0.left"); [ "$n" -gt 0 ] || exec %s "$@"\necho $((n - 1)) >"$0.left"; exit 143\n' \
      "$(command -v ps)" >"$T/tree/.lab/mute/ps"
    chmod +x "$T/tree/.lab/mute/ps" && echo "$1" >"$T/tree/.lab/mute/ps.left"
  }
  mute 1 'echo signalled; kill -TERM $$'
  nothing_runs_on 143 signalled
  mute 100000 'sleep() { SECONDS=$((SECONDS + 20)); }; echo signalled; kill -TERM $$'
  exits 1 "ps says nothing" "$copy" nonsense
  [ -e "$held" ] || bad "the test gave its lock back without knowing what still runs"
  kill -9 "$(cat "$pidfile")"
  probe "" 'bad "a planted failure"'
  sed -i.bak 's/^  end_started || {$/  true || {/' "$T/tree/lab/test-cluster-stop.sh"
  caught "left a process running" nothing_runs_on 1 "a planted failure"
}

# signal_at_start: a stop signal between the start of a download and the note of its process number.
# The signal is sent by a line put into a copy of up.sh, so that it hits that moment every time. The
# line waits until the download says that it runs: a limit of 10 s that is met only if it never does.
# shellcheck disable=SC2016 # lines of up.sh
signal_at_start() {
  fresh
  local at=$T/download.pid
  sed '/^  "\$@" <\/dev\/null &$/a\
  for _ in $(seq 200); do [ ! -s '"$at"' ] || break; /bin/sleep 0.05; done; [ ! -s '"$at"' ] || kill -TERM $$' \
    "$ROOT/lab/cluster/up.sh" >"$T/tree/lab/cluster/up.sh"
  grep -q 'kill -TERM' "$T/tree/lab/cluster/up.sh" || bad "the signal could not be put into up.sh"
  stand curl 'echo $$ >"'"$at"'"; exec /bin/sleep 30'
  stopped() {
    local status=0
    rm -f "$at"
    "$T/tree/lab/cluster/up.sh" q1 >"$T/out" 2>&1 || status=$?
    [ -s "$at" ] || bad "the download never started: $(cat "$T/out")"
    [ "$status" -eq 143 ] || bad "a signal at the start of a download: exit $status: $(cat "$T/out")"
    ! ps -o stat= -p "$(cat "$at")" | grep -qv '^Z' || bad "the download is still at work after up.sh ended"
  }
  stopped
  grep -v '^  child=\${child:-' "$T/tree/lab/cluster/up.sh" >"$T/up.planted" && cp "$T/up.planted" "$T/tree/lab/cluster/up.sh"
  caught "still at work" stopped
  kill "$(cat "$at")" 2>/dev/null || true
}

# quick_audit: audit_matches on a log written by hand. minus does not promise the order of the two
# lines of a call.
quick_audit() {
  local call='{"stream":1,"t_in":1798761600500000,"call_in":{"op":"put","key":"/registry/configmaps/default/x"}}'
  local answer='{"stream":1,"call_in":{"accepted":true,"revision":5}}'
  cat >"$T/audit.log" <<'END'
{"verb":"create","objectRef":{"resource":"configmaps","name":"x"},"responseStatus":{"code":201},"requestReceivedTimestamp":"2027-01-01T00:00:00.000000Z","stageTimestamp":"2027-01-01T00:00:01.000000Z"}
END
  # Stream 2 is a call of another kind of object: its answer alone is no call of ours.
  printf '%s\n' "$call" "$answer" '{"stream":2,"call_in":{"accepted":true,"revision":6}}' >"$T/minus.jsonl"
  audit_matches "$T/audit.log" "$T/minus.jsonl" 1798761700
  printf '%s\n' "$answer" "$call" >"$T/minus.jsonl"
  audit_matches "$T/audit.log" "$T/minus.jsonl" 1798761700
  echo "$call" >"$T/minus.jsonl" # a call with no answer was not accepted
  caught "a write without its call" audit_matches "$T/audit.log" "$T/minus.jsonl" 1798761700
}
