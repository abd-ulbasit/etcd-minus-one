#!/usr/bin/env bash
# Check that scripts/affected.sh names the jobs it should. A rule that is wrong there would skip a job
# on a draft pull request and nobody would see it: GitHub shows a skipped job as passed.
set -euo pipefail
cd "$(dirname "$0")/.."

all='check specs baseline mutants'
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
expect 'check baseline mutants' internal/agree/run.go
expect 'check baseline mutants' internal/new/README.md
expect 'check baseline mutants' go.mod
expect 'check baseline mutants' go.sum
expect 'check baseline' cmd/minus/main.go
expect 'check baseline' lab/run.sh
expect 'check baseline' contract/requests.txt
expect 'check mutants' scripts/mutants.sh
expect 'check mutants' scripts/mutants-allowed.txt
expect 'check mutants' scripts/mutants-test.sh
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

# The files of this repository that no rule knows, so that they run everything. They are listed here on
# purpose. A new folder or file without a rule fails until somebody writes its rule or adds it here.
on_purpose='.github/dependabot.yml
.gitignore
scripts/affected-test.sh
scripts/affected.sh
scripts/check-text.sh
scripts/coverage-test.sh
scripts/coverage.sh'
unknown=$(git ls-files --cached --others --exclude-standard | LC_ALL=C sort |
  scripts/affected.sh 2>&1 >/dev/null | sed 's/^affected.sh: no rule for //')
printf 'affected-test.sh: no rule knows these files, so a change to one runs every job:\n%s\n' "$unknown"
if [ "$unknown" != "$on_purpose" ]; then
  echo "affected-test.sh: that is not the list in this script (< is missing there, > is listed for nothing):" >&2
  diff <(echo "$unknown") <(echo "$on_purpose") >&2 || true
  failed=1
fi
exit $failed
