# shellcheck shell=bash
# The stand-ins of lab/test-cluster-run.sh, which sources this: a copy of the scripts in which Docker,
# Go and every program that lab/cluster/run.sh calls only write down that they were called.
#
# It exists so that the order of a run, a step that fails and a signal can be tried without a cluster.
# If the stand-ins were kinder than the real programs, run.sh could pass here and fail there.
# shellcheck disable=SC2154 # T is that of lab/test-cluster-run.sh
# shellcheck disable=SC2016 # the stand-ins expand what stands in single quotes

# put FILE: a program from standard input.
put() { { echo '#!/usr/bin/env bash'; cat; } >"$1" && chmod +x "$1"; }

# at STEP NAME: write down that STEP ran for the run of NAME. FAIL=STEP or STEP:ROW:VARIANT makes it
# fail. HOLD=STEP makes it wait to be stopped by a signal.
common_of_stand_ins() {
  cat <<'END'
# For a program that ignores signals, as down.sh does: end once one has reached our process group.
# perl sets them back to their defaults, which no shell can do for one that it was started deaf to.
until_signalled() { perl -e '$SIG{TERM} = $SIG{HUP} = $SIG{INT} = "DEFAULT"; sleep 60'; }
tag_of() { local n=$1; n=${n#em1-}; n=${n#ca-}; n=${n#r}; n=${n%-*}; echo "${n/-/:}"; }
fails() { [ "${FAIL:-}" = "$1" ] || [ "${FAIL:-}" = "$1:$tag" ]; }
at() {
  tag=$(tag_of "$2")
  ! env | grep -q '=LEFT$' || { echo "left in the shell: $(env | grep '=LEFT$')" >&2; exit 1; }
  echo "$1 $tag" >>"$W/calls"
  if [ "${HOLD:-}" = "$1" ] && [ ! -e "$W/held-$1-${tag/:/-}" ]; then # once: down.sh is called again
    : >"$W/held-$1-${tag/:/-}"
    held
  fi
  ! fails "$1" || { echo "the stand-in: $1 fails" >&2; exit 1; }
}
END
}

stand_ins() {
  TREE=$T/tree
  export W=$T/world
  mkdir -p "$T/bin" "$TREE/lab/cluster" "$TREE/scripts"
  TREE=$(cd -P "$TREE" && pwd)
  cp "$ROOT/lab/env.sh" "$ROOT/lab/collect.sh" "$ROOT/lab/search.sh" "$TREE/lab/"
  cp "$ROOT/lab/cluster/run.sh" "$ROOT/lab/cluster/common.sh" "$ROOT/lab/cluster/rules.yaml" "$TREE/lab/cluster/"
  echo "# the etcd.sh of row 7" >"$TREE/lab/cluster/etcd.sh" # run.sh only copies it
  cp "$ROOT/scripts/check-text.sh" "$TREE/scripts/"
  { common_of_stand_ins; echo 'held() { exec sleep 30; }'; } >"$T/common.sh"
  echo 'exit 0' | put "$TREE/lab/fetch.sh"
  echo 'exit 0' | put "$TREE/lab/etcd.sh"

  # lab/run.sh: run A. It writes the log of minus and runs the client that it was given.
  put "$TREE/lab/run.sh" <<END
source "$T/common.sh"
at runA "\$RUN_NAME"
echo "port \$tag \$PORT_BASE" >>"\$W/calls"
echo "flags-a \$tag \${MINUS_FLAGS:-}" >>"\$W/calls"
dir=\$(dirname "\$0")/../.lab/\$RUN_NAME
mkdir -p "\$dir" && echo '{"kind":"run","part":"A"}' >"\$dir/minus.jsonl"
[ "\$1" = etcd ] || exit 9
shift
RUN=\$dir MINUS_PORT=\$((PORT_BASE + 1)) "\$@"
END

  # up.sh, as the real one: it holds a lock, and on a signal or a failure it removes what it made.
  put "$TREE/lab/cluster/up.sh" <<END
source "$T/common.sh"
name=\$1
shift
lab=\$(dirname "\$0")/../../.lab
mkdir -p "\$lab/cluster-\$name/node/audit"
: >"\$lab/cluster-\$name.lock"
made=""
trap '[ -n "\$made" ] || rm -f "\$lab/cluster-\$name.lock" "\$W/cluster-\$name"' EXIT
trap 'exit 143' TERM HUP
: >"\$W/cluster-\$name"
at up "\$name"
echo "flags-b \$tag \$*" >>"\$W/calls"
echo "runid \$tag \${RUN_ID:-none}" >>"\$W/calls"
echo '{"kind":"run","part":"B"}' >"\$lab/cluster-\$name/node/minus.jsonl"
echo '{}' >"\$lab/cluster-\$name/node/audit/audit.log"
made=1
END

  put "$TREE/lab/cluster/down.sh" <<END
trap '' HUP INT QUIT TERM
source "$T/common.sh"
held() { until_signalled; }
name=\$1
at_down() { at down "\$name"; }
tag=\$(tag_of "\$name")
[ "\${FAIL:-}" != down-left ] || { echo "the stand-in: down complains" >&2; exit 1; }
rm -f "\$W/cluster-\$name" "\$(dirname "\$0")/../../.lab/cluster-\$name.lock"
echo "down: no cluster em1-\$name of this folder is left"
# A real down.sh says 1 when minus did not end well, also after a failed up.sh.
if [ "\${FAIL:-}" = up ] || [ "\${FAIL:-}" = down ]; then echo "the stand-in: down complains" >&2; echo "down \$tag" >>"\$W/calls"; exit 1; fi
at_down
END

  put "$TREE/lab/cluster/alerts.sh" <<END
source "$T/common.sh"
lab=\$(dirname "\$0")/../../.lab
case \$1 in
  start)
    : >"\$W/alerts-\$2" && : >"\$lab/cluster-\$2.alerts.lock"
    up=""
    trap '[ -n "\$up" ] || rm -f "\$W/alerts-\$2" "\$lab/cluster-\$2.alerts.lock"' EXIT
    trap 'exit 143' TERM HUP
    at alerts-start "\$2"
    up=1 ;;
  stop)
    trap '' HUP INT QUIT TERM
    held() { until_signalled; }
    [ ! -e "\$W/alerts-\$2" ] || at alerts-stop "\$2"
    rm -f "\$W/alerts-\$2" "\$lab/cluster-\$2.alerts.lock" ;;
  *) echo "the stand-in: no such verb" >&2; exit 2 ;;
esac
END

  put "$T/bin/docker" <<END
source "$T/common.sh"
held() { exec sleep 30; }
case \$1 in
  info) [ -z "\${NO_DOCKER:-}" ] || exit 1; echo "\${MEM:-17000000000}" ;;
  version) echo amd64 ;;
  network) [ "\${FAIL:-}" != network ] || exit 1
    printf 'fc00:f853:ccd:e793::/64\n172.18.0.0/16\n' ;;
  exec) shift
    node=\$1 name=\${1#em1-}
    name=\${name%-control-plane}
    shift
    case "\$*" in
      *"get --raw /version") at version "\$name"; echo '{"major": "1", "gitVersion": "v1.37.0"}' ;;
      *"ps --name ^etcd$ -q") echo etcd-id ;;
      *"etcd --version") at etcd-version "\$name"; echo "etcd Version: 3.7.0"; echo "Go Version: go1" ;;
      *"ps --name ^kube-apiserver$ -q")
        if [ ! -e "\$W/stopped-\$name" ] || [ "\${FAIL:-}" = still-there ]; then echo apiserver-id; fi ;;
      "crictl images") printf 'IMAGE TAG IMAGE\nregistry.k8s.io/pause 3.10 abc\n' ;;
      /em1/clusterrun*) client "\$@" ;;
      ss*) at ask-etcd "\$name"
        tag=\$(tag_of "\$name")
        echo 'users:(("minus",pid=1))'
        ! fails around || echo 'users:(("kube-apiserver",pid=2))' ;;
      "systemctl stop kubelet") at stop-kubelet "\$name" ;;
      *"stop -t 70 apiserver-id") at stop-apiserver "\$name"; : >"\$W/stopped-\$name" ;;
      "chmod -R a+rX /em1") at chmod "\$name" ;;
      *) echo "the stand-in: docker exec \$*" >&2; exit 9 ;;
    esac ;;
  *) echo "the stand-in: docker \$*" >&2; exit 9 ;;
esac
END
  # The client in the node. What it says is of the cluster and must not reach the screen.
  sed -i.bak '/^source /a\
client() {\
  shift\
  while [ $# -gt 0 ]; do case $1 in -row) row=$2 ;; -run) id=$2 ;; -minutes) minutes=$2 ;; -image) image=$2 ;; -variant) variant=$2 ;; -prometheus) prometheus=$2 ;; -rules) rules=$2 ;; esac; shift 2; done\
  echo SECRET-answer\
  if [ "${FAIL:-}" = old-client ]; then echo "flag provided but not defined: -variant" >&2; echo "Usage of clusterrun:" >&2; exit 2; fi\
  if [ "${FAIL:-}" = logs-blocked ]; then for d in '"$TREE"'/.lab/cluster-raw/*.logs; do mkdir "$d/leaving" "$d/removing.log"; done; exit 1; fi\
  at client "$name"\
  echo "minutes $tag $minutes" >>"$W/calls"\
  echo "row $tag $row" >>"$W/calls"\
  [ "$image" = registry.k8s.io/pause:3.10 ] || exit 9\
  node='"$TREE"'/.lab/cluster-$name/node\
  [ "$variant" = "${tag#*:}" ] || { echo "the client did not get -variant" >&2; exit 9; }\
  [ "$prometheus" = "http://em1-$name-prometheus:9090" ] || { echo "the client did not get -prometheus" >&2; exit 9; }\
  [ "$rules" = /em1/rules.yaml ] && [ -f "$node/rules.yaml" ] || { echo "the client did not get the rules" >&2; exit 9; }\
  [ "$row" != 7 ] || [ -f "$node/etcd.sh" ] || { echo "row 7 has no etcd.sh" >&2; exit 9; }\
  out='"$TREE"'/.lab/cluster-$name/node/out\
  for f in cluster metrics alerts; do echo "{}" >"$out/$f.jsonl"; done\
  for f in 1 2; do echo "run $id" >"$out/apiserver-$f.log"; done\
}' "$T/bin/docker"
  rm "$T/bin/docker.bak"

  put "$T/bin/df" <<'END'
printf 'Filesystem 1024-blocks Used Available Capacity Mounted\n/dev/x 99 1 %s 1%% /\n' "${DISK:-99000000}"
END
  # go build: every program is a copy of one stand-in.
  put "$T/bin/go" <<END
if [ "\$1" = version ]; then printf 'build\\tvcs.modified=%s\\n' "\$([ -n "\${DIRTY:-}" ] && echo true || echo false)"; fi
[ "\$1" = build ] || exit 0
while [ "\$1" != -o ]; do shift; done
case \$2 in */) for n in judge verdict; do cp "$T/program" "\$2\$n"; done ;; *) cp "$T/program" "\$2" ;; esac
END
  put "$T/program" <<END
source "$T/common.sh"
held() { exec sleep 30; }
case \${0##*/} in
  judge)
    while [ \$# -gt 1 ]; do case \$1 in -save) out=\$2 ;; -run) id=\$2 ;; -etcd-command) etcd=\$2 ;; -cluster-row) row=\$2 ;; -variant) v=\$2 ;; esac; shift 2; done
    [ -z "\${etcd:-}" ] || echo "etcd-command \$row:\$v" >>"\$W/calls"
    mkdir -p "\$out" && echo "{\"run\": \"\$id\"}" >"\$out/result.json" ;;
  verdict) # verdict run -o FILE DIR
    dir=\${!#} file=\$3
    n=\${dir##*/}; n=\${n%-*}; tag=\${n#row}; tag=\${tag/-/:}
    echo "verdict \$tag" >>"\$W/calls"
    ! fails verdict || { echo "the stand-in: verdict fails" >&2; exit 2; }
    sed -n 's/.*"cluster": true.*/ok/p' "\$dir/want.json" | grep -q ok || exit 2
    word=accepted status=0
    ! fails refuse || { word=refused status=1; }
    echo details >"\$file"
    echo "cluster, row \${tag%:*}, \${tag#*:}: \$word, see \$file"
    exit \$status ;;
esac
END
  # collect is the real one. FAIL=collect breaks the run folder just before it.
  mv "$TREE/lab/collect.sh" "$TREE/lab/collect.real.sh"
  put "$TREE/lab/collect.sh" <<END
source "$T/common.sh"
held() { until_signalled; }
n=\${1##*/}; n=\${n%-*}; n=\${n#row}; name=r\$n-x
at collect "\$name"
"\$(dirname "\$0")/collect.real.sh" "\$@"
END
}
