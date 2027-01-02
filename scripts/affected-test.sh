#!/usr/bin/env bash
# Check that scripts/affected.sh names the jobs it should. A rule that is wrong there would skip a job
# on a draft pull request and nobody would see it: GitHub shows a skipped job as passed.
set -euo pipefail
cd "$(dirname "$0")/.."

all='check specs baseline mutants rows cluster cluster-scripts'
failed=0
# expect 'JOB...' [PATH...]: the jobs, in this order, for this list of changed files.
expect() {
  local want=$1 got
  shift
  got=$({ [ $# -eq 0 ] || printf '%s\n' "$@"; } | scripts/affected.sh 2>/dev/null | tr '\n' ' ')
  [ "$got" = "$want " ] && return
  echo "affected-test.sh: line ${BASH_LINENO[0]}: ${*:-an empty list}: want $want, got $got" >&2
  failed=1
}

expect "$all"
expect "$all" Makefile
expect "$all" .github/workflows/check.yml
expect 'check specs' specs/watch.qnt
expect 'check specs' specs/stories/x.json
expect 'check specs' specs/README.md
# What a run in a cluster is made of, judged by or asked about: every package of the programs that
# lab/cluster/run.sh and scripts/cluster-job.sh build, as Go names them. The table is no part of a run.
packages=$(go list -deps ./cmd/{minus,clusterrun,judge,verdict,fits} | sed -n 's|^github.com/abd-ulbasit/etcd-minus-one/||p')
for package in $packages; do
  case $package in
    internal/table) expect 'check baseline mutants rows' "$package/a.go" ;;
    cmd/*) expect 'check baseline rows cluster' "$package/main.go" ;;
    *) expect 'check baseline mutants rows cluster' "$package/a.go" ;;
  esac
done
[ "$(grep -c . <<<"$packages")" -ge 20 ] || { echo "affected-test.sh: go named too few packages: $packages" >&2 && failed=1; }
expect 'check baseline mutants rows cluster' internal/new/README.md
expect 'check baseline mutants rows' internal/fakeetcd/a.go
expect 'check baseline rows' cmd/observe/main.go
expect 'check baseline mutants rows cluster' go.mod
expect 'check baseline mutants rows cluster' go.sum
expect 'check baseline rows cluster cluster-scripts' lab/cluster/up.sh
expect 'check baseline rows cluster cluster-scripts' lab/cluster/rules.yaml
expect 'check baseline rows cluster-scripts' lab/test-cluster.sh
expect 'check baseline rows cluster-scripts' lab/test-cluster-run.sh
expect 'check baseline rows cluster cluster-scripts' lab/env.sh
for script in run fetch etcd collect search; do expect 'check baseline rows cluster' "lab/$script.sh"; done
expect 'check baseline rows' lab/rows.sh
expect 'check cluster' scripts/cluster-job.sh
expect 'check' scripts/cluster-job-test.sh
expect 'check' scripts/cluster-job-workflow.yml
expect 'check' scripts/agree-cluster.sh
expect 'check' .github/workflows/cluster.yml
expect 'check baseline' contract/requests.txt
expect 'check mutants' scripts/mutants.sh
expect 'check mutants' scripts/mutants-allowed.txt
expect 'check mutants' scripts/mutants-test.sh
# The evidence runs have a workflow of their own, and make check tests it and its scripts.
expect 'check' .github/workflows/rows.yml
expect 'check' scripts/short-runs.sh
expect 'check' scripts/short-runs-test.sh
expect 'check' scripts/short-runs-rows.yml
expect 'check' scripts/agree-rows.sh
expect 'check' scripts/held.sh
expect 'check' scripts/held-test.sh
expect 'check' scripts/scrub.sh
expect 'check' scripts/scrub-test.sh
expect 'check' docs/PRD.md
expect 'check' docs/evidence/run/a.log
expect 'check' README.md
expect 'check' CLAUDE.md
expect 'check' LICENSE
expect 'check' CHANGES.md
# Every file of a list counts, not only the first or the last.
expect 'check specs mutants' specs/watch.qnt README.md scripts/mutants.sh
expect "$all" README.md new/file docs/PRD.md
# A path of a new kind is never taken for documentation.
expect "$all" new/file.go
expect "$all" new/README.md
expect "$all" docs.go
expect "$all" main.go
expect "$all" LICENSE.sh
expect "$all" .github/workflows/other.yml
expect "$all" scripts/new.sh
expect "$all" '"docs/a name git had to quote"'
expect "$all" ''
# A last line without a newline is a file too.
got=$(printf 'README.md\nMakefile' | scripts/affected.sh | tr '\n' ' ')
[ "$got" = "$all " ] || { echo "affected-test.sh: the last line was not read: got $got" >&2 && failed=1; }

# The names git gives for a real change. affected-outputs.sh is what the workflow runs on a draft.
root=$PWD
tmp=$(mktemp -d "${TMPDIR:-/tmp}/affected-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
g() { git -C "$tmp" -c user.name=test -c user.email=test -c commit.gpgsign=false "$@"; }
commit() { g add -A && g commit -qm "$1" && g rev-parse HEAD; }
g init -q
mkdir -p "$tmp/specs" "$tmp/internal/a" "$tmp/docs"
echo 'module Watch' >"$tmp/specs/watch.qnt"
echo 'package a' >"$tmp/internal/a/a.go"
base=$(commit base)
# outputs 'specs baseline mutants rows cluster cluster-scripts' HEAD: the six answers for the change from base to HEAD.
outputs() {
  local got
  got=$(cd "$tmp" && "$root/scripts/affected-outputs.sh" "$base" "$2" 2>/dev/null | tr '\n' ' ')
  # shellcheck disable=SC2086 # the six words are six arguments
  [ "$got" = "$(printf 'specs=%s baseline=%s mutants=%s rows=%s cluster=%s cluster-scripts=%s ' $1)" ] && return
  echo "affected-test.sh: line ${BASH_LINENO[0]}: want $1, got $got" >&2
  failed=1
}
# change: a new branch from base, to change something on.
change() { g checkout -q --detach "$base" && mkdir -p "$tmp/docs" "$tmp/internal/a"; }

change && echo words >"$tmp/docs/a.md"
outputs 'false false false false false false' "$(commit docs)"
# A moved file counts where it was and where it is.
change && g mv specs/watch.qnt docs/watch.qnt
outputs 'true false false false false false' "$(commit move)"
change && g rm -q internal/a/a.go
outputs 'false true true true true false' "$(commit delete)"
# git quotes a name with a newline in it, so no line of it can pass for another file.
change && echo words >"$tmp/docs/a
README.md"
outputs 'true true true true true true' "$(commit newline)"
change && g commit -q --allow-empty -m empty
outputs 'true true true true true true' "$(g rev-parse HEAD)"
# What main gained after the branch left it is not a change of the branch.
change && echo words >"$tmp/docs/b.md"
branch=$(commit branch)
change && echo 'module Other' >"$tmp/specs/other.qnt"
base=$(commit main)
outputs 'false false false false false false' "$branch"
if (cd "$tmp" && "$root/scripts/affected-outputs.sh" no-such-commit "$branch") >/dev/null 2>&1; then
  echo "affected-test.sh: affected-outputs.sh passed although git could not compare" >&2 && failed=1
fi

# gate RESULT...: the last job of the workflow passes only if every other one did.
gate() { scripts/gate.sh "$@" >/dev/null 2>&1; }
gate success success success || { echo "affected-test.sh: gate.sh failed with every job passed" >&2 && failed=1; }
for bad in skipped failure cancelled ''; do
  ! gate success "$bad" success || { echo "affected-test.sh: gate.sh passed with a job '$bad'" >&2 && failed=1; }
done
! gate || { echo "affected-test.sh: gate.sh passed with no job at all" >&2 && failed=1; }
# On main four jobs may be left out, and only when tested-tree.sh said so.
TESTED=true gate success skipped skipped skipped success skipped ||
  { echo "affected-test.sh: gate.sh failed though four tested jobs were skipped" >&2 && failed=1; }
for bad in 'success skipped skipped skipped success success' 'skipped skipped skipped skipped skipped success' \
  'success skipped skipped skipped failure skipped' 'success skipped skipped skipped failure success' \
  'success success success'; do
  # shellcheck disable=SC2086 # one word for each job
  ! TESTED=true gate $bad || { echo "affected-test.sh: gate.sh passed a tested commit with $bad" >&2 && failed=1; }
done
! TESTED=false gate success skipped skipped skipped success skipped ||
  { echo "affected-test.sh: gate.sh let jobs be skipped that were not tested" >&2 && failed=1; }

# shellcheck source=scripts/affected-test-workflow.sh
source scripts/affected-test-workflow.sh # .github/workflows/check.yml

# The job rows is worth nothing if its target runs no break or no twin, so the recipe is pinned too.
# recipe TARGET FILE: what "make TARGET" runs.
recipe() { sed -n "/^$1:/,/^\$/ s/^	//p" "$2"; }
# shellcheck disable=SC2016 # make expands these, not the shell
quick='@ROWS_QUICK=1 ROWS_MINUTES=2 lab/rows.sh $(foreach r,$(ROWS),$(r):break $(r):twin)'
[ "$(recipe rows-quick Makefile)" = "$quick" ] || { echo "affected-test.sh: make rows-quick must run: $quick" >&2 && failed=1; }
# shellcheck disable=SC2016
sed '/ROWS_QUICK=1/s/\$(r):break //' Makefile >"$tmp/Makefile"
[ "$(recipe rows-quick "$tmp/Makefile")" != "$quick" ] || { echo "affected-test.sh: a rows-quick without a break was not seen" >&2 && failed=1; }

# make check is what runs the tests of the scripts, this one too, so what it runs is pinned.
# checks FILE: what "make check" runs.
checks() { sed -n 's/^check: \(.*\) ##.*/\1/p' "$1"; }
all_checks='fmt vet test coverage-test affected-test tested-tree-test short-runs-test held-test scrub-test cluster-job-test evidence shellcheck check-text'
[ "$(checks Makefile)" = "$all_checks" ] || { echo "affected-test.sh: make check must run: $all_checks" >&2 && failed=1; }
for t in tested-tree-test short-runs-test held-test scrub-test cluster-job-test evidence; do
  sed "/^check:/s/ $t//" Makefile >"$tmp/Makefile"
  [ "$(checks "$tmp/Makefile")" != "$all_checks" ] || { echo "affected-test.sh: a make check without $t was not seen" >&2 && failed=1; }
done

# The targets that test a script or the text have its name, and run it and nothing else. "evidence" runs
# the script of its name too, which is in lab/.
for script in scripts/{coverage-test,affected-test,tested-tree-test,short-runs-test,held-test,scrub-test,cluster-job-test,check-text}.sh lab/evidence.sh; do
  t=${script##*/} t=${t%.sh}
  [ "$(recipe "$t" Makefile)" = "$script" ] || { echo "affected-test.sh: make $t must run $script" >&2 && failed=1; }
  sed "s|^\(	\)$script$|\1-$script|" Makefile >"$tmp/Makefile"
  [ "$(recipe "$t" "$tmp/Makefile")" != "$script" ] || { echo "affected-test.sh: a make $t that ignores a failure was not seen" >&2 && failed=1; }
done

# A new package under internal/ fails here already, not only in the mutation run.
scripts/mutants.sh check || failed=1

# The files of this repository that no rule knows, so that they run everything. They are listed here on
# purpose. A new folder or file without a rule fails until somebody writes its rule or adds it here.
on_purpose='.github/dependabot.yml
.gitignore
scripts/affected-outputs.sh
scripts/affected-test-workflow.sh
scripts/affected-test.sh
scripts/affected.sh
scripts/check-text.sh
scripts/coverage-test.sh
scripts/coverage.sh
scripts/gate.sh
scripts/made-row1.sh
scripts/tested-tree-test.sh
scripts/tested-tree.sh'
unknown=$(git ls-files --cached --others --exclude-standard | LC_ALL=C sort |
  scripts/affected.sh 2>&1 >/dev/null | sed 's/^affected.sh: no rule for //')
printf 'affected-test.sh: no rule knows these files, so a change to one runs every job:\n%s\n' "$unknown"
if [ "$unknown" != "$on_purpose" ]; then
  echo "affected-test.sh: that is not the list in this script (< is missing there, > is listed for nothing):" >&2
  diff <(echo "$unknown") <(echo "$on_purpose") >&2 || true
  failed=1
fi
exit $failed
