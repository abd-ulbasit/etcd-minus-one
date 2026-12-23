#!/usr/bin/env bash
# Start a fresh etcd and recorder (and, with "all", a kube-apiserver), run a command, then stop everything.
# Usage: lab/run.sh etcd|all COMMAND...
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"

mode=${1:-}
[[ $mode == etcd || $mode == all ]] && [ $# -ge 2 ] || { echo "usage: lab/run.sh etcd|all COMMAND..." >&2; exit 2; }
shift

# A server left over from elsewhere would answer in place of ours, so refuse to start.
for port in "$ETCD_PORT" "$ETCD_PEER_PORT" "$RECORDER_PORT" "$API_PORT"; do
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then echo "port $port is already in use" >&2; exit 1; fi
done

"$ROOT/lab/fetch.sh" envtest
rm -rf "$RUN"
mkdir -p "$RUN"
(cd "$ROOT" && go build -o "$RUN/recorder" ./cmd/recorder)

# start COMMAND...: run it in the background, at the head of its own process group, so that cleanup can
# stop it together with everything it started. Ctrl-C then reaches only this script, which does the rest.
pids=()
start() {
  set -m
  "$@" &
  pids+=($!)
  set +m
}
cleanup() {
  local status=$? i
  trap '' INT TERM
  # Newest first: the command, then the API server, the recorder and etcd.
  for ((i = ${#pids[@]} - 1; i >= 0; i--)); do
    # A negative number means the whole group. The redirect hides the shell's "Terminated" notes.
    {
      kill -- "-${pids[i]}" || continue
      for _ in $(seq 100); do kill -0 -- "-${pids[i]}" || break; sleep 0.1; done
      kill -9 -- "-${pids[i]}" || true
      wait "${pids[i]}" || true
    } 2>/dev/null
  done
  [ "$status" -eq 0 ] || echo "failed: logs are in .lab/run" >&2
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# wait_for NAME CHECK...: wait until CHECK passes, as long as the newest process stays alive.
wait_for() {
  local name=$1 pid=${pids[${#pids[@]} - 1]}
  shift
  for _ in $(seq 300); do
    kill -0 "$pid" 2>/dev/null || break
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 0.2
  done
  echo "$name did not become ready" >&2
  tail -n 20 "$RUN/$name.log" >&2
  exit 1
}

start "$BIN/etcd" --data-dir="$RUN/etcd-data" \
  --listen-client-urls="http://127.0.0.1:$ETCD_PORT" --advertise-client-urls="http://127.0.0.1:$ETCD_PORT" \
  --listen-peer-urls="http://127.0.0.1:$ETCD_PEER_PORT" --initial-advertise-peer-urls="http://127.0.0.1:$ETCD_PEER_PORT" \
  --initial-cluster="default=http://127.0.0.1:$ETCD_PEER_PORT" >"$RUN/etcd.log" 2>&1
wait_for etcd curl -fsS "http://127.0.0.1:$ETCD_PORT/health"

start "$RUN/recorder" -listen "127.0.0.1:$RECORDER_PORT" -etcd "127.0.0.1:$ETCD_PORT" -log "$RUN/requests.log" >"$RUN/recorder.log" 2>&1
wait_for recorder bash -c "exec 3<>/dev/tcp/127.0.0.1/$RECORDER_PORT"

if [ "$mode" = all ]; then
  "$ROOT/lab/certs.sh"
  # A short compaction interval, so that compaction requests show up within one run.
  start "$BIN/kube-apiserver" --etcd-servers="http://127.0.0.1:$RECORDER_PORT" --etcd-compaction-interval=5s \
    --bind-address=127.0.0.1 --advertise-address=127.0.0.1 --endpoint-reconciler-type=none --secure-port="$API_PORT" \
    --tls-cert-file="$RUN/pki/serving.crt" --tls-private-key-file="$RUN/pki/serving.key" \
    --client-ca-file="$RUN/pki/ca.crt" --authorization-mode=RBAC \
    --service-account-issuer=https://lab.local --service-account-key-file="$RUN/pki/sa.pub" \
    --service-account-signing-key-file="$RUN/pki/sa.key" >"$RUN/apiserver.log" 2>&1
  wait_for apiserver "$BIN/kubectl" get --raw /readyz
fi

# In the background so that a signal reaches the traps at once.
start "$@"
wait $!
