#!/usr/bin/env bash
# Check that scripts/scrub.sh removes what must not be uploaded and keeps the rest.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/scrub-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "scrub-test.sh: $1" >&2 && failed=1; }

mkdir -p "$tmp/raw/b" "$tmp/raw/break-1/b"
# Put together here, so that scripts/check-text.sh does not find them in this file.
echo "at /ho""me/somebody/x" >"$tmp/raw/b/home.log"
# A real run lies two folders down, and no path below names it.
echo "at /ho""me/somebody/x" >"$tmp/raw/break-1/b/deep.log"
echo "mail somebody""@example.org" >"$tmp/raw/mail.jsonl"
printf 'binary\0 ghp_%s\n' aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >"$tmp/raw/token"
echo "BEGIN RSA PRIVATE"" KEY" >"$tmp/step.log"
echo "nothing to hide" >"$tmp/raw/b/good.log"
ln -s "$tmp/step.log" "$tmp/raw/link"
# A path that is not there is a run that failed early. A path given twice is what the globs give.
scripts/scrub.sh "$tmp/raw" "$tmp/step.log" "$tmp/raw/b/home.log" "$tmp/none/*.log" >"$tmp/out" 2>&1 ||
  fail "it failed: $(cat "$tmp/out")"
left=$(cd "$tmp" && find . ! -type d ! -path ./out | LC_ALL=C sort)
[ "$left" = ./raw/b/good.log ] || fail "want only raw/b/good.log left, got: $left"
! grep -qE 'somebody|ghp_' "$tmp/out" || fail 'it printed what it found'

# A pattern added to check-text.sh and not used here would be let through without a word.
mkdir -p "$tmp/copy"
cp scripts/scrub.sh "$tmp/copy/"
sed "s/^names=(/patterns+=('one more')\nnames=(/" scripts/check-text.sh >"$tmp/copy/check-text.sh"
! "$tmp/copy/scrub.sh" "$tmp/raw" >/dev/null 2>&1 || fail 'passed with a pattern it does not use'

# A file that cannot be read was not looked at, so the upload must not happen.
echo words >"$tmp/raw/unreadable" && chmod 000 "$tmp/raw/unreadable"
! scripts/scrub.sh "$tmp/raw" >/dev/null 2>&1 || fail 'passed a file it could not read'
exit $failed
