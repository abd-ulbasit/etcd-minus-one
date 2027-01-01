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

# shellcheck disable=SC2016 # the stand-ins and sed expand what stands in single quotes
quick_up() {
  local PATH=$T/stand:$PATH want dir
  export PATH
  mkdir -p "$T/stand"
  want=$(sed -n "/^  kind)/,/^  rules)/s/.*$PLATFORM) want=\([0-9a-f]*\).*/\1/p" "$ROOT/lab/fetch.sh")
  stand docker 'echo "$*" >>"'"$T"'/six.calls"; case $1 in version) echo amd64 ;; ps) ;; *) exit 1 ;; esac'
  # All six wait for each other here, so that all have seen that the folder is not there.
  stand curl 'echo >>"'"$T"'/curls"; for _ in $(seq 100); do [ $(wc -l <"'"$T"'/curls") -ge 6 ] && break; sleep 0.1; done
while [ "$1" != -o ]; do shift; done; echo kind >"$2"'
  stand sha256sum "echo '$want  x'"
  stand shasum "echo '$want  x'"
  stand go 'while [ "$1" != -o ]; do shift; done; : >"$2"'
  stand sudo 'exit 0'

  fresh
  six
  dir=$(cd -P "$T/tree" && pwd)/.lab/cluster-q1
  [ ! -e "$dir/out" ] && [ ! -e "$T/tree/.lab/kind-$KIND_VERSION-$PLATFORM/out" ] || bad "fetch.sh left a folder out/"
  kind_yaml "$dir/kind.yaml" "$dir/node"
  sed 's/hostPath: "\([^"]*\)"/hostPath: ""\1""/' "$dir/kind.yaml" >"$T/kind.planted"
  caught "kind.yaml does not mount" kind_yaml "$T/kind.planted" "$dir/node"
  # The same six, with the move into place as it was, which lets only two of them through.
  sed -e 's/^mv "\$tmp\/out" "\$dest" .*/mv "$tmp\/out" "$dest"/' -e '/^rm -rf "\$dest\/out"/d' \
    "$ROOT/lab/fetch.sh" >"$T/tree/lab/fetch.sh"
  rm "$T/six.calls" "$T/curls"
  caught "of six up.sh at once [0-5] got to Docker" six
  signal_at_start
}

# signal_at_start: a stop signal between the start of a download and the note of its process number.
# The signal is sent by a line put into a copy of up.sh, so that it hits that moment every time.
# shellcheck disable=SC2016 # lines of up.sh
signal_at_start() {
  fresh
  sed '/^  "\$@" <\/dev\/null &$/a\
  kill -TERM $$' "$ROOT/lab/cluster/up.sh" >"$T/tree/lab/cluster/up.sh"
  grep -q 'kill -TERM' "$T/tree/lab/cluster/up.sh" || bad "the signal could not be put into up.sh"
  stand curl 'exec -a "em1 stand-in download" sleep 30'
  stopped() {
    local status=0
    "$T/tree/lab/cluster/up.sh" q1 >"$T/out" 2>&1 || status=$?
    [ "$status" -eq 143 ] || bad "a signal at the start of a download: exit $status: $(cat "$T/out")"
    sleep 0.5
    ! pgrep -f "em1 stand-in download" >/dev/null || bad "the download is still at work after up.sh ended"
  }
  stopped
  grep -v '^  child=\${child:-' "$T/tree/lab/cluster/up.sh" >"$T/up.planted" && cp "$T/up.planted" "$T/tree/lab/cluster/up.sh"
  caught "still at work" stopped
  pkill -f "em1 stand-in download" || true
}
