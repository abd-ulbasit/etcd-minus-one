#!/usr/bin/env bash
# Make throwaway certificates and a kubeconfig for one run, in the pki folder of the run.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"

mkdir -p "$RUN/pki"
cd "$RUN/pki"
quiet() { "$@" >openssl.log 2>&1 || { cat openssl.log >&2; exit 1; }; }

# issue NAME SUBJECT EXTENSIONS: a key and a certificate signed by the run's own CA.
issue() {
  printf '%s\n' "$3" >"$1.ext"
  quiet openssl req -newkey rsa:2048 -nodes -subj "$2" -keyout "$1.key" -out "$1.csr"
  quiet openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 2 -extfile "$1.ext" -out "$1.crt"
}

quiet openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=lab-ca -keyout ca.key -out ca.crt
issue serving /CN=kube-apiserver "subjectAltName=IP:127.0.0.1,DNS:localhost"
issue admin /O=system:masters/CN=admin "extendedKeyUsage=clientAuth"
quiet openssl genrsa -out sa.key 2048
quiet openssl rsa -in sa.key -pubout -out sa.pub

kubectl=$BIN/kubectl
quiet "$kubectl" config set-cluster lab --server="https://127.0.0.1:$API_PORT" --certificate-authority=ca.crt --embed-certs=true
quiet "$kubectl" config set-credentials admin --client-certificate=admin.crt --client-key=admin.key --embed-certs=true
quiet "$kubectl" config set-context lab --cluster=lab --user=admin
quiet "$kubectl" config use-context lab
