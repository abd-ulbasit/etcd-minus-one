#!/usr/bin/env bash
# tested-tree.sh REPO COMMIT: did a pull request already pass every job on exactly the files of COMMIT, a
# commit of main? Then it prints the jobs that need not run again, as "check=false", and "tested=true".
# Otherwise it prints nothing, which runs every job, and says why on standard error.
# The mutation tests are never among them: a pull request tries only the packages that it can reach, and
# main tries all. If this said too much, a commit of main would look checked and nobody would have looked.
# It asks GitHub with gh. Any doubt, a failed request too, is a no.
set -euo pipefail
[ $# -eq 2 ] || { echo "usage: tested-tree.sh REPO COMMIT" >&2; exit 2; }
repo=$1 commit=$2

no() { echo "tested-tree.sh: every job runs: $1" >&2; exit 0; }
# ask WHAT PATH FILTER: one answer of the API, which must not be empty.
ask() {
  answer=$(gh api "repos/$repo/$2" --jq "$3") || no "asking for $1 failed"
  [ -n "$answer" ] || no "there is no $1"
}

ask "merged pull request of $commit" "commits/$commit/pulls" \
  ".[] | select(.merged_at != null and .merge_commit_sha == \"$commit\") | .head.sha"
head=$answer
[[ $head =~ ^[0-9a-f]{40}$ ]] || no "not one head of a pull request: $head"

ask "tree and parent of $commit" "git/commits/$commit" '"\(.tree.sha) \(.parents | map(.sha) | join(","))"'
read -r tree parent <<<"$answer"
[[ $parent =~ ^[0-9a-f]{40}$ ]] || no "$commit has not one parent"
ask "tree of $head" "git/commits/$head" .tree.sha
[ "$answer" = "$tree" ] || no "the files of $commit are not those of $head"
# The run of a pull request checks out its head merged with main. That was the head's own tree only if
# the head already held all of main.
ask "distance from $parent to $head" "compare/$parent...$head" .behind_by
[ "$answer" = 0 ] || no "$head did not hold all of main"

ask "newest run of check.yml on $head" \
  "actions/workflows/check.yml/runs?event=pull_request&head_sha=$head&per_page=1" \
  '.workflow_runs[0] // empty | "\(.id) \(.status) \(.conclusion) \(.head_sha)"'
read -r run rest <<<"$answer"
[ "$rest" = "completed success $head" ] || no "the newest run on $head is not a success: $answer"
# The run of a draft leaves jobs out and is a success all the same but for gate. So look at each job.
ask "jobs of run $run" "actions/runs/$run/jobs?per_page=100" \
  '"\(any(.jobs[]; .name == "gate")) \(all(.jobs[]; .conclusion == "success")) \(.total_count == (.jobs | length))"'
[ "$answer" = "true true true" ] || no "not every job of run $run passed"

echo "tested-tree.sh: run $run passed every job on the files of $commit" >&2
printf '%s=false\n' check specs baseline row1
echo tested=true
