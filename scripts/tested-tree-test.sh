#!/usr/bin/env bash
# Check that scripts/tested-tree.sh lets a commit of main skip jobs only when a pull request passed every
# job on the same files. gh is a stand-in that gives the answers of GitHub from files.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/tested-tree-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "tested-tree-test.sh: line ${BASH_LINENO[1]}: $1" >&2 && failed=1; }

id() { printf "$1%.0s" {1..40}; } # a commit or a tree: one digit, forty times
commit=$(id c) head=$(id a) parent=$(id b) tree=$(id d)
mkdir "$tmp/bin"
cat >"$tmp/bin/gh" <<'END'
#!/usr/bin/env bash
# gh api PATH --jq FILTER
[ "$1 $3" = "api --jq" ] || { echo "gh: called with $*" >&2; exit 2; }
case $2 in
  repos/o/r/commits/*/pulls) file=pulls ;;
  repos/o/r/git/commits/cccc*) file=commit ;;
  repos/o/r/git/commits/aaaa*) file=head ;;
  repos/o/r/compare/bbbb*...aaaa*) file=compare ;;
  "repos/o/r/actions/workflows/check.yml/runs?event=pull_request&head_sha=aaaa"*) file=runs ;;
  "repos/o/r/actions/runs/7/jobs?per_page=100") file=jobs ;;
  *) echo "gh: not a path that it should ask: $2" >&2; exit 1 ;;
esac
[ -f "$ANSWERS/$file" ] || { echo '{"message": "Bad gateway"}' && exit 1; }
jq -r "$4" <"$ANSWERS/$file"
END
chmod +x "$tmp/bin/gh"

# github: put the answers of a good pull request in place. sed on one of them then plants a change.
github() {
  mkdir -p "$tmp/answers"
  cat >"$tmp/answers/pulls" <<END
[{"merged_at": "2026-12-26T08:07:55Z", "merge_commit_sha": "$commit", "head": {"sha": "$head"}}]
END
  echo "{\"tree\": {\"sha\": \"$tree\"}, \"parents\": [{\"sha\": \"$parent\"}]}" >"$tmp/answers/commit"
  echo "{\"tree\": {\"sha\": \"$tree\"}, \"parents\": [{\"sha\": \"$(id e)\"}, {\"sha\": \"$parent\"}]}" >"$tmp/answers/head"
  echo '{"behind_by": 0, "ahead_by": 3}' >"$tmp/answers/compare"
  cat >"$tmp/answers/runs" <<END
{"workflow_runs": [{"id": 7, "status": "completed", "conclusion": "success", "head_sha": "$head"}]}
END
  cat >"$tmp/answers/jobs" <<'END'
{"total_count": 3, "jobs": [
{"name": "check", "conclusion": "success"},
{"name": "rows", "conclusion": "success"},
{"name": "gate", "conclusion": "success"}]}
END
}
ask() { ANSWERS=$tmp/answers PATH=$tmp/bin:$PATH scripts/tested-tree.sh o/r "$commit" 2>"$tmp/why"; }

github
[ "$(ask | tr '\n' ' ')" = 'check=false specs=false baseline=false rows=false tested=true ' ] ||
  fail "a pull request that passed everything on these files: $(ask) $(cat "$tmp/why")"

# doubt WHY FILE COMMAND...: with COMMAND's change to the answer FILE every job must run, for the reason WHY.
doubt() {
  local why=$1 file=$2 got
  shift 2
  github
  "$@" <"$tmp/answers/$file" >"$tmp/changed"
  ! cmp -s "$tmp/changed" "$tmp/answers/$file" || fail "the plant changed nothing"
  mv "$tmp/changed" "$tmp/answers/$file"
  got=$(ask) || fail "it failed: $(cat "$tmp/why")"
  [ -z "$got" ] || fail "$file: want no answer, got $got"
  grep -q "every job runs: .*$why" "$tmp/why" || fail "$file: want the reason '$why', got $(cat "$tmp/why")"
}
doubt 'no merged pull request' pulls sed 's/^.*$/[]/'
doubt 'no merged pull request' pulls sed 's/"merged_at": "[^"]*"/"merged_at": null/'
doubt 'no merged pull request' pulls sed 's/"merge_commit_sha": "c/"merge_commit_sha": "d/'
doubt 'not one head' pulls sed 's/^\[\(.*\)\]$/[\1, \1]/'
doubt 'has not one parent' commit sed 's/\[\(.*\)\]/[\1, \1]/'
doubt 'has not one parent' commit sed 's/\[.*\]/[]/'
doubt 'are not those of' head sed 's/"sha": "d/"sha": "f/'
doubt 'did not hold all of main' compare sed 's/"behind_by": 0/"behind_by": 1/'
doubt 'no newest run' runs sed 's/\[.*\]/[]/'
doubt 'is not a success' runs sed 's/"success"/"failure"/'
doubt 'is not a success' runs sed 's/"completed", "conclusion": "success"/"in_progress", "conclusion": null/'
doubt 'is not a success' runs sed 's/"head_sha": "a/"head_sha": "b/'
doubt 'not every job' jobs sed 's/"check", "conclusion": "success"/"check", "conclusion": "skipped"/'
doubt 'not every job' jobs sed 's/"gate"/"goal"/'
doubt 'not every job' jobs sed 's/"total_count": 3/"total_count": 4/'
doubt 'not every job' jobs sed '2,4d; s/3, "jobs": \[/0, "jobs": []}/'
for file in pulls commit head compare runs jobs; do
  github
  rm "$tmp/answers/$file"
  got=$(ask) || fail "$file: it failed"
  [ -z "$got" ] || fail "GitHub does not answer for $file: got $got"
  grep -q 'every job runs: asking for .* failed' "$tmp/why" || fail "$file: got the reason $(cat "$tmp/why")"
done
! scripts/tested-tree.sh o/r 2>/dev/null || fail 'it passed without a commit'
exit $failed
