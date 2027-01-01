#!/usr/bin/env bash
# Check lab/collect.sh. lab/test.sh sources this and lends it "fail", "said", T and ROOT.
#
# It exists so that no file grows too long. If it were wrong, a home path could be published, or half
# a run could look whole.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

# What lab/collect.sh takes and refuses. No server is needed. What must be refused is put together
# here, so that this file does not hold it: scripts/check-text.sh would refuse it too.
raw=$T/raw
whole=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/observation.jsonl b/metrics.jsonl
  b/apiserver-1.log b/apiserver-2.log)
fresh() {
  local file # the loops below use that name too
  rm -rf "$raw" "$T/got" "$T/got.partial"
  mkdir -p "$raw/a/saved" "$raw/b"
  for file in "${whole[@]}"; do echo "nothing to hide" >"$raw/$file"; done
}
collect() { "$ROOT/lab/collect.sh" "$raw" "$T/got" >"$T/out" 2>&1; }
fresh
collect || { cat "$T/out" >&2; fail "collect refused a clean folder"; }
[ -f "$T/got/want.json" ] || fail "collect did not keep want.json"
for file in "${whole[@]:1}"; do
  [ "$(gzip -dc "$T/got/$file.gz")" = "nothing to hide" ] || fail "collect did not keep $file, gzipped"
done
! collect || fail "collect wrote over a folder that was there"
said "already there"
# refuses TEXT: the folder is not taken, for this reason, and nothing that looks collected is left.
refuses() {
  ! collect || fail "collect took a folder that it must refuse: $1"
  said "$1"
  { [ ! -e "$T/got" ] && [ ! -e "$T/got.partial" ]; } || fail "collect refused and still left a folder: $1"
}
planted() { # FILE WHAT TEXT
  fresh
  printf 'first\n%s\n' "$3" >"$raw/$1"
  refuses "$1:2: $2"
  ! grep -qF -- "$3" "$T/out" || fail "collect printed what it must keep to itself"
}
planted b/apiserver-2.log "home folder path" "$(printf 'open /%s/someone/x' Users)"
planted a/saved/result.json "home folder path" "$(printf '"/%s/someone/x"' home)"
planted b/metrics.jsonl "email address" "$(printf 'someone%sexample.org' @)"
planted want.json "token or private key" "$(printf 'BEGIN %s KEY' PRIVATE)"
fresh
gzip -n "$raw/b/apiserver-1.log"
cp "$raw/b/apiserver-1.log.gz" "$raw/b/apiserver-1.log"
refuses "b/apiserver-1.log.gz is zipped"
fresh
ln -s /nowhere "$raw/b/extra"
refuses "b/extra is neither a file nor a folder"
for file in "${whole[@]}"; do
  fresh
  rm "$raw/$file"
  refuses "$file is missing"
done

# A collecting that fails half way, here at the gzip, leaves no folder that looks whole.
mkdir -p "$T/no-gzip"
printf '#!/bin/sh\nexit 1\n' >"$T/no-gzip/gzip"
chmod +x "$T/no-gzip/gzip"
fresh
! PATH="$T/no-gzip:$PATH" collect || fail "collect passed although gzip failed"
[ ! -e "$T/got" ] || fail "collect failed half way and left a folder that looks whole"

# The folder of a run in a cluster. It is filled by other programs with what they like, so only the
# files of a run are taken, and no address of the world outside the cluster.
old=("${whole[@]}")
whole=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/cluster.jsonl b/audit.jsonl
  b/metrics.jsonl b/alerts.jsonl b/apiserver-1.log b/apiserver-2.log)
want() { echo "{\"row\": 4, \"variant\": \"break\", \"run\": \"r1\", $1}" >"$raw/want.json"; }
cluster() {
  local file
  fresh
  want '"cluster": true, "network": "172.18.0.0/16"'
  printf 'run r1\nnothing to hide\n' | tee "$raw/b/apiserver-1.log" >"$raw/b/apiserver-2.log"
  mkdir -p "$raw/a/saved/clients/client-1"
  for file in requests.jsonl clients/client-1/operations.json clients/client-1/watch.json; do
    echo "nothing to hide" >"$raw/a/saved/$file"
  done
}
# What the logs of a cluster do hold: addresses inside it or of nobody, and much that only looks so.
cluster
printf '%s\n' "127.0.0.1:2377 127.255.255.254 10.96.0.1 10.244.255.255 172.18.0.1 172.18.255.254" \
  '[::]:6443 [::1]:443 0.0.0.0 ::ffff:10.244.0.5 "sourceIPs":["::1"]' \
  "v1.37.0 2027-01-01T12:00:00.000000Z 12:00:00 1.3.6.1.5.5.7.3.1 1.2.840.10045 02:42:ac:12:00:02" \
  "Cache::Add(key) k8s.io/apiserver/pkg/storage::" \
  'fd00::5 [fc00:f853:ccd:e793::2]:443 a\nfd12:3456::1 ?a=%2210.244.0.5%22 \u003e::1' \
  "client-ca::kube-system::requestheader ca::aggregator ipv6:: ?h=%5B::1%5D %3E::1" >>"$raw/b/audit.jsonl"
collect || { cat "$T/out" >&2; fail "collect refused a clean folder of a cluster run"; }
for file in "${whole[@]:1}" a/saved/requests.jsonl a/saved/clients/client-1/watch.json; do
  [ -f "$T/got/$file.gz" ] || fail "collect did not keep $file of a cluster run, gzipped"
done
cluster
"$ROOT/lab/collect.sh" "$raw/" "$T/got" >"$T/out" 2>&1 || fail "collect refused a folder given with a slash"

for file in "${whole[@]}"; do
  cluster
  rm "$raw/$file"
  refuses "$file is missing"
done
for extra in b/kubeconfig b/kubelet.log b/node.log b/observation.jsonl b/apiserver-3.log kubeconfig \
  a/saved/kubeconfig a/saved/clients/client-1/more.json b/apiserver-1.log.bak .DS_Store; do
  cluster
  echo "client-key-data: $(printf 'LS0t%s' LS1CRUdJTiBSU0Eg)" >"$raw/$extra"
  refuses "$extra is not a file of a cluster run"
  ! grep -q LS1CRUd "$T/out" || fail "collect printed a key"
done
cluster
mkdir -p "$raw/a/saved/clients/client-1/deeper"
echo x >"$raw/a/saved/clients/client-1/deeper/operations.json"
refuses "a/saved/clients/client-1/deeper is not a file of a cluster run"

planted_in() { # FILE LINE WHAT TEXT: as planted, in a folder of a cluster run
  cluster
  printf 'run r1\n%s\n' "$4" >"$raw/$1"
  refuses "$1:$2: $3"
  ! grep -qF -- "$4" "$T/out" || fail "collect printed what it must keep to itself"
}
planted_in b/cluster.jsonl 2 "home folder path" "$(printf '/%s/someone/x' Users)"
# A path or an address may be written with escapes, as JSON and URLs do.
planted_in b/audit.jsonl 2 "home folder path" "$(printf '\\/%s\\/someone\\/x' Users)"
planted_in b/audit.jsonl 2 "home folder path" "$(printf '?f=%%2F%s%%2Fsomeone' home)"
planted_in b/apiserver-1.log 2 "email address" "$(printf 'someone%%40example.org')"
for before in "" a ab; do
  planted_in b/minus.jsonl 2 "base64 of a PEM block" "$(printf '%s-----BEGIN RSA %s KEY-----' "$before" PRIVATE | base64)"
done
# What cannot be read as text cannot be searched: UTF-16, or a zipped file under a plain name.
for odd in 'a\0b\0' "$(echo x | gzip -n | od -An -v -to1 | tr -s ' \n' ' ' | sed 's/ *$//; s/ /\\/g')"; do
  cluster
  printf '%b' "$odd" >"$raw/b/audit.jsonl"
  refuses "b/audit.jsonl has a NUL byte"
done
# Five to a file, and all five lines must be named: starting collect for each would take long.
for five in "203.0.113.7 8.8.8.8.443 192.168.1.5 10.97.0.1 10.245.0.1" \
  "172.19.0.2 128.0.0.1 v203.0.113.7. ::ffff:203.0.113.7 2001:db8::1" \
  "fe80::42:acff:fe12:2 2001:db8:1:2:3:4:5:6 [2a00::5]:443 addr:2001:db8:: ::2" \
  '%22203.0.113.7%22 ?a\u0026203.0.113.7 2001%3Adb8%3A%3A1 a\n2001:db8:1:2:3:4:5:6 fe80::1%25eth0' \
  "2001:db8:1:2:3:4:5:6:443 add:2001:db8:1:2:3:4:5:6 2001:db8::1is isfe80::1 2001:db8::1_a" \
  "::1:2 ::1234:5678 ::ffff:c000:201 ::ffff:1234:1 fec0::1"; do
  cluster
  # shellcheck disable=SC2086 # one address a line
  { echo "run r1" && printf '{"sourceIPs":["%s"]}\n' $five; } >"$raw/b/audit.jsonl"
  refuses "b/audit.jsonl:2,3,4,5,6: address"
  ! grep -qE '203|2001|fd00|fe80|192\.168' "$T/out" || fail "collect printed an address"
done
planted_in b/apiserver-2.log 2 address "dial tcp 203.0.113.7:443: refused"
# "%45" is also an escape: the address must be found in the text as it is.
planted_in b/apiserver-2.log 2 address "loss 100%45.67.89.10"
# And an IPv6 address: undone, "%73" glues an "s" to it, and "beefs" is no group of an address.
planted_in b/apiserver-2.log 2 address "to 2001:db8::beef%73"

# The first line of a log of the API server says whose it is.
for first in "nothing to hide" "run r2" "run r1 " ""; do
  for log in b/apiserver-1.log b/apiserver-2.log; do
    cluster
    printf '%s\nrun r1\n' "$first" >"$raw/$log"
    refuses "$log: the first line is not \"run ID\" of want.json"
  done
done
refuses_want() { # REASON WANT
  cluster
  want "$2"
  refuses "$1"
}
refuses_want "is not true" '"cluster": "true", "network": "172.18.0.0/16"'
refuses_want "is not true" '"cluster": false'
refuses_want "is a file of a cluster run, and want.json does not say" '"x": 1'
for network in "" '"network": "203.0.113.0/24"' '"network": "172.18.0.0/8"' '"network": "0.0.0.0/0"' \
  '"network": "172.32.0.0/16"' '"network": "172.18.0.0"' '"network": "172.16.0.0/12"'; do
  refuses_want "want.json names no private network" "\"cluster\": true${network:+, $network}"
done
cluster
echo '{"cluster": true, "network": "172.18.0.0/16"}' >"$raw/want.json"
refuses "want.json has no run ID"
# A grep that cannot look must not pass for a grep that found nothing.
mkdir -p "$T/no-grep"
# Each search for addresses, that of IPv4 and that of IPv6.
for search in '-naoE' "'::|'"; do
  printf '#!/bin/sh\ncase "$*" in *%s*) exit 2 ;; esac\nexec %s "$@"\n' "$search" "$(command -v grep)" >"$T/no-grep/grep"
  chmod +x "$T/no-grep/grep"
  cluster
  ! PATH="$T/no-grep:$PATH" collect || fail "collect passed although grep failed"
  said "cannot look for addresses"
done
whole=("${old[@]}")
