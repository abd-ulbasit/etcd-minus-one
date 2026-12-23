#!/usr/bin/env bash
# Fail on an em dash, a home folder path, an email address or a token-like string in the repository's text files.
# Looks at tracked files and new files that are not ignored.
# Skipped: LICENSE (standard text), go.sum and package-lock.json (generated lock files).
set -euo pipefail
cd "$(dirname "$0")/.."

emdash=$(printf '\342\200\224')
patterns=(
  "$emdash"
  '/(Users|home)/[A-Za-z0-9_]'
  '[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'
  'gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{20,}\.eyJ|BEGIN [A-Z ]*PRIVATE KEY'
)
names=("em dash" "home folder path" "email address" "token or private key")

list=$(mktemp)
trap 'rm -f "$list"' EXIT
# -z: without it git puts quotes around unusual names, and those files would be skipped.
git ls-files -z --cached --others --exclude-standard >"$list"

failed=0
while IFS= read -r -d '' file; do
  case $file in LICENSE | go.sum | */package-lock.json) continue ;; esac
  [ -f "$file" ] || continue
  for i in "${!patterns[@]}"; do
    # grep: 0 found, 1 not found, anything else is its own failure.
    status=0
    found=$(LC_ALL=C grep -nIE -- "${patterns[i]}" "$file") || status=$?
    [ "$status" -le 1 ] || exit "$status"
    if [ "$status" -eq 0 ]; then
      printf '%s\n' "$found" | cut -d: -f1 | sed "s|^|$file:|; s|$|: ${names[i]}|" >&2
      failed=1
    fi
  done
done <"$list"
exit $failed
