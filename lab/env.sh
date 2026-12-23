#!/usr/bin/env bash
# Shared paths, versions and ports for the lab scripts. Source it, do not run it.
# Every port can be changed from the environment. All of them listen on localhost only.
# shellcheck disable=SC2034  # the variables are used by the scripts that source this file

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
LAB=$ROOT/.lab
RUN=$LAB/run

K8S_VERSION=1.37.0
SHELLCHECK_VERSION=0.12.0
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) PLATFORM=darwin-arm64 ;;
  Linux-x86_64) PLATFORM=linux-amd64 ;;
  Linux-aarch64 | Linux-arm64) PLATFORM=linux-arm64 ;;
  *) echo "unsupported platform: $(uname -s)-$(uname -m)" >&2; exit 2 ;;
esac
BIN=$LAB/envtest-$K8S_VERSION-$PLATFORM
SHELLCHECK=$LAB/shellcheck-$SHELLCHECK_VERSION-$PLATFORM/shellcheck

ETCD_PORT=${ETCD_PORT:-21790}
RECORDER_PORT=${RECORDER_PORT:-21791}
ETCD_PEER_PORT=${ETCD_PEER_PORT:-21792}
API_PORT=${API_PORT:-21443}
export KUBECONFIG=$RUN/kubeconfig
export KUBECACHEDIR=$RUN/kube-cache # kubectl would otherwise write under the home folder
