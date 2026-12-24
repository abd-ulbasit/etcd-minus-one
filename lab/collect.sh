#!/usr/bin/env bash
# Make the folder of a run that may be kept and published. Usage: lab/collect.sh FROM TO
# FROM holds the plain files of a whole run. TO gets them with those under a/ and b/ gzipped. A
# file with a home path, an email address or a token or key in it is refused, and so are a missing
# file and anything that is neither a file nor a folder. Then there is no TO at all.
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
from=$1 to=$2

# The patterns are read from scripts/check-text.sh, so that there is one list and not two. Its first
# one, the em dash, is about our own words and not about what a run may give away.
patterns=() names=()
eval "$(sed -n '/^emdash=/,/^names=/p' "$(dirname "$0")/../scripts/check-text.sh")"
if [ "${#patterns[@]}" -ne 4 ] || [ "${#names[@]}" -ne 4 ] || [ "${names[0]}" != "em dash" ]; then
  fail "scripts/check-text.sh no longer has its patterns where they are read from"
fi

[ -d "$from" ] || fail "$from is not a folder"
for name in want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/observation.jsonl b/metrics.jsonl \
  b/apiserver-1.log b/apiserver-2.log; do
  [ -f "$from/$name" ] || fail "$name is missing: this is not a whole run"
done

# A link would be copied as it is, with a path that was never looked at.
other=$(find "$from" ! -type f ! -type d)
[ -z "$other" ] || fail "$(head -n 1 <<<"${other//"$from"\//}") is neither a file nor a folder"

refused=0
while IFS= read -r -d '' file; do
  name=${file#"$from"/}
  [[ $name != *.gz ]] || fail "$name is zipped, so it cannot be looked into"
  for i in 1 2 3; do
    # -a: a file that looks binary is searched too. grep: 0 found, 1 not found, else it failed.
    status=0
    found=$(LC_ALL=C grep -naE -- "${patterns[i]}" "$file") || status=$?
    [ "$status" -le 1 ] || fail "grep failed on $name"
    [ "$status" -eq 0 ] || continue
    # The line numbers only: printing what was found would put it into one more log.
    echo "lab/collect.sh: refused $name:$(cut -d: -f1 <<<"$found" | head -n 5 | paste -sd, -): ${names[i]}" >&2
    refused=1
  done
done < <(find "$from" -type f -print0)
[ "$refused" -eq 0 ] || exit 1

# Built under another name and moved into place last: what is there under TO is whole.
{ [ ! -e "$to" ] && [ ! -e "$to.partial" ]; } || fail "$to is already there, whole or partial"
mkdir -p "$(dirname "$to")"
cp -R "$from" "$to.partial"
find "$to.partial/a" "$to.partial/b" -type f -exec gzip -n {} +
mv "$to.partial" "$to"
