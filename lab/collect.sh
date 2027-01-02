#!/usr/bin/env bash
# Make the folder of a run that may be kept and published. Usage: lab/collect.sh FROM TO
# FROM holds the plain files of a whole run. TO gets them with those under a/ and b/ gzipped. A
# file with a home path, an email address or a token or key in it is refused, and so are a missing
# file and anything that is neither a file nor a folder. Then there is no TO at all.
#
# The folder of a run in a cluster, whose want.json says "cluster": true, is held to more: it has the
# files of such a run and nothing else, each log of the API server starts with "run ID", every file is
# text without a NUL byte, and none has an address outside the cluster, whose own network want.json
# names. Its files are searched as they are and again with the escapes of JSON and URLs undone, once.
#
# Not looked for in them:
#   - A key without a mark: a whole kubeconfig in base64 (the marks inside are then encoded twice), a
#     key in DER, a token without a known start. The audit policy of the cluster records no Secrets.
#   - An IPv4 address written with dashes, or among six or more numbers with dots, or as the last four
#     of five: real logs write dates, IDs, versions and OIDs that way.
#   - 2001:db8::beefis, 2001:db8::1:http, \x20 and an escape of an escape: these programs write none.
#
# What is not looked for: the logs of the API server name it "apiserver-HASH", a hash of the host
# name without salt. Who guesses the host name can confirm it. Publish runs from GitHub's machines,
# not from your own.
#
# It exists because the logs of a run are written by other programs, on somebody's own machine, and
# are meant to be published. If it were wrong, a home folder or a key would go out with them, or
# half a run would look like a whole one.
set -euo pipefail

fail() { echo "lab/collect.sh: $1" >&2; exit 1; }
[ $# -eq 2 ] || { echo "usage: lab/collect.sh FROM TO" >&2; exit 2; }
from=${1%/} to=$2

# The search itself, which scripts/cluster-job.sh uses too.
# shellcheck source=lab/search.sh
source "$(dirname "$0")/search.sh"

[ -d "$from" ] || fail "$from is not a folder"
[ -f "$from/want.json" ] || fail "want.json is missing: this is not a whole run"
if grep -q '"cluster"' "$from/want.json"; then
  grep -Eq '"cluster"[[:space:]]*:[[:space:]]*true' "$from/want.json" ||
    fail 'want.json: "cluster" is there and is not true'
  cluster=1
fi

files=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/metrics.jsonl b/apiserver-1.log b/apiserver-2.log)
if [ -n "$cluster" ]; then
  files+=(b/cluster.jsonl b/audit.jsonl b/alerts.jsonl)
else
  files+=(b/observation.jsonl)
  # Without this a run in a cluster whose want.json does not say so would get the fewer checks.
  for name in b/cluster.jsonl b/audit.jsonl b/alerts.jsonl; do
    [ ! -e "$from/$name" ] || fail "$name is a file of a cluster run, and want.json does not say \"cluster\": true"
  done
fi
for name in "${files[@]}"; do
  [ -f "$from/$name" ] || fail "$name is missing: this is not a whole run"
done

# A link would be copied as it is, with a path that was never looked at.
other=$(find "$from" ! -type f ! -type d)
[ -z "$other" ] || fail "$(head -n 1 <<<"${other//"$from"\//}") is neither a file nor a folder"

if [ -n "$cluster" ]; then
  # Everything that may be there, so that a kubeconfig or the log of the kubelet cannot slip in.
  allowed='^(want\.json|a|a/minus\.jsonl|a/saved|a/saved/(result\.json|requests\.jsonl)|a/saved/clients'
  allowed+='|a/saved/clients/client-[0-9]+(/(operations|watch)\.json)?'
  allowed+='|b|b/(minus|cluster|audit|metrics|alerts)\.jsonl|b/apiserver-[12]\.log)$'
  while IFS= read -r -d '' entry; do
    [[ ${entry#"$from"/} =~ $allowed ]] || fail "${entry#"$from"/} is not a file of a cluster run"
  done < <(find "$from" -mindepth 1 -print0)

  run=$(field "$from/want.json" run '[A-Za-z0-9._-]*')
  [[ $run =~ ^[A-Za-z0-9._-]+$ ]] || fail "want.json has no run ID"
  for name in b/apiserver-1.log b/apiserver-2.log; do
    [ "$(head -n 1 "$from/$name")" = "run $run" ] || fail "$name: the first line is not \"run ID\" of want.json"
  done

  search_as_cluster "$(field "$from/want.json" network '[0-9./]*')" ||
    fail "want.json names no private network of at least /16"
fi

refused=0
while IFS= read -r -d '' file; do
  name=${file#"$from"/}
  [[ $name != *.gz ]] || fail "$name is zipped, so it cannot be looked into"
  status=0
  found=$(search "$file" "$name") || status=$?
  [ "$status" -le 1 ] || fail "$found"
  # shellcheck disable=SC2001 # one prefix for each line
  [ "$status" -eq 0 ] || { sed 's|^|lab/collect.sh: refused |' <<<"$found" >&2 && refused=1; }
done < <(find "$from" -type f -print0)
[ "$refused" -eq 0 ] || exit 1

# Built under another name and moved into place last: what is there under TO is whole.
{ [ ! -e "$to" ] && [ ! -e "$to.partial" ]; } || fail "$to is already there, whole or partial"
mkdir -p "$(dirname "$to")"
cp -R "$from" "$to.partial"
find "$to.partial/a" "$to.partial/b" -type f -exec gzip -n {} +
mv "$to.partial" "$to"
