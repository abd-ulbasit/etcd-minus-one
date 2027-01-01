#!/usr/bin/env bash
# Shared paths, versions and ports for the lab scripts. Source it, do not run it.
# Each run has its own folder and ports, so that several can run side by side. RUN_NAME picks the
# folder under .lab/, PORT_BASE moves all ports together, and each port can still be set on its own.
# All ports listen on localhost only. If two runs shared a folder or a port, one would answer for the
# other, or delete its files.
# shellcheck disable=SC2034  # the variables are used by the scripts that source this file

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
LAB=$ROOT/.lab
RUN_NAME=${RUN_NAME:-run}
# run.sh deletes this folder, so the name must not reach outside .lab/ or hit a downloaded tool.
case $RUN_NAME in
  .* | *[!A-Za-z0-9._-]* | *.lock | envtest-* | shellcheck-* | kind-* | helm-* | kube-prometheus-stack-* | fetch.*)
    echo "RUN_NAME $RUN_NAME: want a new folder name of letters, digits, dot, dash or underscore" >&2
    exit 2 ;;
esac
RUN=$LAB/$RUN_NAME

K8S_VERSION=1.37.0
SHELLCHECK_VERSION=0.12.0
# The whole cluster of milestone 3 (lab/cluster/): the default node image of this kind, by digest.
# https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0
KIND_VERSION=0.33.0
NODE_IMAGE=kindest/node:v$K8S_VERSION@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) PLATFORM=darwin-arm64 ;;
  Linux-x86_64) PLATFORM=linux-amd64 ;;
  Linux-aarch64 | Linux-arm64) PLATFORM=linux-arm64 ;;
  *) echo "unsupported platform: $(uname -s)-$(uname -m)" >&2; exit 2 ;;
esac
BIN=$LAB/envtest-$K8S_VERSION-$PLATFORM
SHELLCHECK=$LAB/shellcheck-$SHELLCHECK_VERSION-$PLATFORM/shellcheck
KIND=$LAB/kind-$KIND_VERSION-$PLATFORM/kind
# Only lab/cluster/render-rules.sh runs Helm: nobody needs it to use what it made.
HELM_VERSION=4.1.4
HELM=$LAB/helm-$HELM_VERSION-$PLATFORM/helm

# PORT_BASE gives etcd that port, then minus, etcd's peer port and the API server the next three.
base=21790 api_base=21443
if [ -n "${PORT_BASE:-}" ]; then
  # No leading zero, which the shell would read as octal.
  if ! [[ $PORT_BASE =~ ^[1-9][0-9]{0,4}$ ]] || [ "$PORT_BASE" -gt 65532 ]; then
    echo "PORT_BASE $PORT_BASE: want a port from 1 to 65532" >&2
    exit 2
  fi
  base=$PORT_BASE api_base=$((PORT_BASE + 3))
fi
ETCD_PORT=${ETCD_PORT:-$base}
MINUS_PORT=${MINUS_PORT:-$((base + 1))}
ETCD_PEER_PORT=${ETCD_PEER_PORT:-$((base + 2))}
API_PORT=${API_PORT:-$api_base}
export KUBECONFIG=$RUN/kubeconfig
export KUBECACHEDIR=$RUN/kube-cache # kubectl would otherwise write under the home folder

# take_lock FILE: make FILE, or fail if it is there. bash makes it in one step, so of two callers at the
# same moment one gets it. "mkdir" does not promise that: the one of Ubuntu 26.04 (uutils 0.10.0) looks
# first and creates second, and often told both callers of lab/test-lock.sh that it made the folder.
take_lock() { (set -C; : >"$1") 2>/dev/null; }

# port_in_use PORT: does something on localhost answer there?
port_in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

# command_of PID: the command line of a process, or nothing if there is no such process. It fails if ps
# says nothing for 30 seconds about a process that is there.
# SIGTERM and SIGHUP end the ps of Linux even where its caller ignores them, because ps sets handlers of
# its own: https://gitlab.com/procps-ng/procps/-/blob/v4.0.6/src/ps/display.c#L661-L682
# lab/rows.sh sends SIGTERM every second until a run is gone. In this run, with every line logged, ps
# said nothing about an etcd that was alive. It was taken for dead and left behind:
# https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/53141593253
command_of() {
  local said end=$((SECONDS + 30))
  until said=$(ps -ww -p "$1" -o command= 2>/dev/null); do
    kill -0 "$1" 2>/dev/null || return 0
    [ "$SECONDS" -lt "$end" ] || return 1
    sleep 0.1 || true # a signal to the whole group ends sleep too
  done
  echo "$said"
}

# say MESSAGE: to stderr, and go on if nobody can read it: set -e must not end a clean-up there. bash
# 3.2 keeps what it could not write and puts it into the next $(...); the echo to /dev/null takes it.
# A script that uses it must not be killed by SIGPIPE: it traps it like a stop signal, or ignores it.
say() { echo "$1" >&2 || echo >/dev/null; }
