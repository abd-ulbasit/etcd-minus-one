#!/usr/bin/env bash
# Usage: scripts/scrub.sh PATH... . Remove every file under the paths that holds a home path, an
# email address or a token or key, before a workflow uploads them.
#
# It exists because a failed run is uploaded so that its reason can be read, and lab/collect.sh may
# have failed it for exactly such a file, or never have looked. The repository is public. If it
# were wrong, a key would be published with the artifact.
set -euo pipefail

# One list of patterns, read from scripts/check-text.sh as lab/collect.sh does. The first is the em
# dash, which gives nothing away.
patterns=() names=()
eval "$(sed -n '/^emdash=/,/^names=/p' "$(dirname "$0")/check-text.sh")"
[ "${#patterns[@]}" -eq 4 ] && [ "${names[0]}" = "em dash" ] ||
  { echo "scrub.sh: scripts/check-text.sh no longer has its patterns where they are read from" >&2 && exit 1; }

for path in "$@"; do
  # A run that failed early left less, and then a glob stands for nothing.
  [ -e "$path" ] || continue
  # A link would be uploaded as what it points to, which was not looked at.
  find "$path" ! -type f ! -type d -delete
  while IFS= read -r -d '' file; do
    # grep: 0 found, 1 not found, else it failed, and then nothing may be uploaded.
    status=0
    LC_ALL=C grep -qaE -e "${patterns[1]}" -e "${patterns[2]}" -e "${patterns[3]}" -- "$file" || status=$?
    [ "$status" -le 1 ] || { echo "scrub.sh: could not read $file" >&2 && exit 1; }
    [ "$status" -eq 0 ] || continue
    rm -- "$file"
    echo "scrub.sh: not uploaded, it holds a home path, an email address or a token: $file"
  done < <(find "$path" -type f -print0)
done
