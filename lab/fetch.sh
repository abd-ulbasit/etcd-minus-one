#!/usr/bin/env bash
# Download a pinned tool into .lab/ and check its sha256. Usage: lab/fetch.sh envtest|shellcheck|kind|rules|helm
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"

case "${1:-}" in
  envtest) # kube-apiserver, etcd and kubectl, built by the controller-tools project
    dest=$BIN strip=2 # the archive holds controller-tools/envtest/
    url=https://github.com/kubernetes-sigs/controller-tools/releases/download/envtest-v$K8S_VERSION/envtest-v$K8S_VERSION-$PLATFORM.tar.gz
    case $PLATFORM in
      darwin-arm64) want=23cb186d265b8c7d6cd9934f03731b4981e2c06f0fbaccc6d4803958d030fba0 ;;
      linux-amd64) want=f03faedfc68d2a78cee5cb02618bb44e7f67044f4c5fc957f72d3307fda61a9c ;;
      linux-arm64) want=ff2a0cdcadd0a6b3181faa4758e28fc63b774d2e40f29f62645dd7fa0b881a2c ;;
    esac
    ;;
  shellcheck)
    dest=$(dirname "$SHELLCHECK") strip=1
    case $PLATFORM in
      darwin-arm64) arch=darwin.aarch64 want=c014f7e5f766d68c9ce6f2cd322f8c2b7e531dc7ad7f008b30ec76b6d606a307 ;;
      linux-amd64) arch=linux.x86_64 want=11b3672390576d2dc9d7172d52d51a90f917100b07e0f840a1a96bcc6bc9294e ;;
      linux-arm64) arch=linux.aarch64 want=67c620344c90f87fe229844d537bc45499c9e6bb93efeb136d0ccf05b6f51aed ;;
    esac
    url=https://github.com/koalaman/shellcheck/releases/download/v$SHELLCHECK_VERSION/shellcheck-v$SHELLCHECK_VERSION.$arch.tar.gz
    ;;
  kind) # one program, not an archive
    dest=$(dirname "$KIND") strip=""
    url=https://github.com/kubernetes-sigs/kind/releases/download/v$KIND_VERSION/kind-$PLATFORM
    case $PLATFORM in
      darwin-arm64) want=0c8c7dbe5e23594a198b786c4bc13dacc101fa6196b0cb0b23a1ca44e61f4b4f ;;
      linux-amd64) want=aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d ;;
      linux-arm64) want=20022bee6cfcd5086cb7234d218e3454e6090022f2a8f55d1fa7fcf42c3867a2 ;;
    esac
    ;;
  rules) # the chart with the usual default alert rules; we only read its files as text
    chart=kube-prometheus-stack-96.9.4
    dest=$LAB/$chart strip=1 # the archive holds kube-prometheus-stack/
    url=https://github.com/prometheus-community/helm-charts/releases/download/$chart/$chart.tgz
    want=720eb76111998920ce0218228eef3073bc01e365a92d5adc4f78aac31477e86a # the same on every platform
    ;;
  # Last on purpose: lab/test-cluster-quick.sh reads the sum of kind from between "kind)" and "rules)".
  helm) # renders the rules of the chart, see lab/cluster/render-rules.sh
    dest=$(dirname "$HELM") strip=1 # the archive holds a folder with the platform's name
    url=https://get.helm.sh/helm-v$HELM_VERSION-$PLATFORM.tar.gz
    case $PLATFORM in
      darwin-arm64) want=7c2eca678e8001fa863cdf8cbf6ac1b3799f9404a89eb55c08260ef5732e658d ;;
      linux-amd64) want=70b2c30a19da4db264dfd68c8a3664e05093a361cefd89572ffb36f8abfa3d09 ;;
      linux-arm64) want=13d03672be289045d2ff00e4e345d61de1c6f21c1257a45955a30e8ae036d8f1 ;;
    esac
    ;;
  *) echo "usage: lab/fetch.sh envtest|shellcheck|kind|rules|helm" >&2; exit 2 ;;
esac

[ -d "$dest" ] && exit 0
mkdir -p "$LAB"
tmp=$(mktemp -d "$LAB/fetch.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
echo "fetching $url"
curl -fsSL --retry 3 -o "$tmp/archive" "$url"
if command -v sha256sum >/dev/null; then got=$(sha256sum "$tmp/archive"); else got=$(shasum -a 256 "$tmp/archive"); fi
got=${got%% *}
[ "$got" = "$want" ] || { echo "sha256 mismatch for $url: got $got, want $want" >&2; exit 1; }
mkdir "$tmp/out"
if [ -n "$strip" ]; then
  tar -xf "$tmp/archive" -C "$tmp/out" --strip-components="$strip"
else
  mv "$tmp/archive" "$tmp/out/kind"
  chmod +x "$tmp/out/kind"
fi
# Moving into place last means a half download is never used.
# Several calls on a fresh folder may all get here. The first makes the folder. A later "mv" moves
# its own copy into it, as out/, or fails because that is there already: either way the tool is there.
why=$(mv "$tmp/out" "$dest" 2>&1) || [ -d "$dest" ] || { echo "could not move $url into place: $why" >&2; exit 1; }
rm -rf "$dest/out" || true
