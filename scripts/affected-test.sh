#!/usr/bin/env bash
# Check that scripts/affected.sh names the jobs it should. A rule that is wrong there would skip a job
# on a draft pull request and nobody would see it: GitHub shows a skipped job as passed.
set -euo pipefail
cd "$(dirname "$0")/.."

all='check specs baseline mutants rows'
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
expect 'check baseline mutants rows' internal/agree/run.go
expect 'check baseline mutants rows' internal/new/README.md
expect 'check baseline mutants rows' go.mod
expect 'check baseline mutants rows' go.sum
expect 'check baseline rows' cmd/minus/main.go
expect 'check baseline rows' lab/run.sh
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
# outputs 'specs baseline mutants rows' HEAD: the four answers for the change from base to HEAD.
outputs() {
  local got
  got=$(cd "$tmp" && "$root/scripts/affected-outputs.sh" "$base" "$2" 2>/dev/null | tr '\n' ' ')
  # shellcheck disable=SC2086 # the four words are four arguments
  [ "$got" = "$(printf 'specs=%s baseline=%s mutants=%s rows=%s ' $1)" ] && return
  echo "affected-test.sh: line ${BASH_LINENO[0]}: want $1, got $got" >&2
  failed=1
}
# change: a new branch from base, to change something on.
change() { g checkout -q --detach "$base" && mkdir -p "$tmp/docs" "$tmp/internal/a"; }

change && echo words >"$tmp/docs/a.md"
outputs 'false false false false' "$(commit docs)"
# A moved file counts where it was and where it is.
change && g mv specs/watch.qnt docs/watch.qnt
outputs 'true false false false' "$(commit move)"
change && g rm -q internal/a/a.go
outputs 'false true true true' "$(commit delete)"
# git quotes a name with a newline in it, so no line of it can pass for another file.
change && echo words >"$tmp/docs/a
README.md"
outputs 'true true true true' "$(commit newline)"
change && g commit -q --allow-empty -m empty
outputs 'true true true true' "$(g rev-parse HEAD)"
# What main gained after the branch left it is not a change of the branch.
change && echo words >"$tmp/docs/b.md"
branch=$(commit branch)
change && echo 'module Other' >"$tmp/specs/other.qnt"
base=$(commit main)
outputs 'false false false false' "$branch"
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

# What the workflow does with these cannot be run here, so its lines must be exactly these: what starts
# it, which jobs wait for which, when each runs, what it runs, where the answers come from, which
# commit is checked out, what a pull request leaves untried, what main need not run again, and how many
# jobs run at once: seven on a pull request, so that the mutation tests of main or rows.yml can run one
# beside it.
want=$(
  cat <<'END'
    branches: [main]
    branches: [main]
    types: [opened, synchronize, reopened, ready_for_review]
  group: ${{ github.workflow }}-${{ github.event.pull_request.number || github.run_id }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
      check: ${{ steps.main.outputs.check }}
      specs: ${{ steps.draft.outputs.specs || steps.main.outputs.specs }}
      baseline: ${{ steps.draft.outputs.baseline || steps.main.outputs.baseline }}
      mutants: ${{ steps.draft.outputs.mutants }}
      rows: ${{ steps.draft.outputs.rows || steps.main.outputs.rows }}
      tested: ${{ steps.main.outputs.tested }}
          fetch-depth: 0 # the merge base is needed
        if: github.event.pull_request.draft == true
        run: scripts/affected-outputs.sh "$BASE" "$HEAD" | tee -a "$GITHUB_OUTPUT"
        if: github.event_name == 'push'
        run: scripts/tested-tree.sh "$GITHUB_REPOSITORY" "$GITHUB_SHA" | tee -a "$GITHUB_OUTPUT"
    needs: changes
    if: ${{ !cancelled() && (needs.changes.result != 'success' || needs.changes.outputs.check != 'false') }}
      - run: make check
    needs: changes
    if: ${{ !cancelled() && (needs.changes.result != 'success' || needs.changes.outputs.specs != 'false') }}
      - run: make specs
    needs: [changes, specs]
    if: ${{ !cancelled() && (needs.changes.result != 'success' || needs.changes.outputs.baseline != 'false') }}
      - run: make baseline
    needs: changes
    if: ${{ !cancelled() && (needs.changes.result != 'success' || needs.changes.outputs.mutants != 'false') }}
      max-parallel: ${{ github.event_name == 'push' && 1 || 10 }}
      matrix:
          fetch-depth: 0 # "affected" compares the head of a pull request with its base
      - run: make mutants PART="${{ matrix.part }} $AFFECTED"
          AFFECTED: ${{ github.event_name == 'pull_request' && matrix.part != 'fuzz' && format('affected {0} {1}', github.event.pull_request.base.sha, github.event.pull_request.head.sha) || '' }}
    needs: [changes, check]
    if: ${{ !cancelled() && needs.check.result == 'success' && (needs.changes.result != 'success' || needs.changes.outputs.rows != 'false') }}
      - run: make rows-quick ROWS="1 2 3 4 5 6 7 8 9"
      - id: scrub
        if: failure()
        run: scripts/scrub.sh .lab/rows-raw .lab/rows-verdicts .lab/rows-*/*.log
        if: failure() && steps.scrub.outcome == 'success'
    needs: [changes, check, specs, baseline, mutants, rows]
    if: always()
          RESULTS: ${{ join(needs.*.result, ' ') }}
          TESTED: ${{ needs.changes.outputs.tested }}
        run: scripts/gate.sh $RESULTS
END
)
# The whole of the job rows, without comments and action versions: which commit it runs, how long it
# may take, and what it uploads. A path too many there would publish the keys of the lab.
want_rows=$(
  cat <<'END'
  rows:
    needs: [changes, check]
    if: ${{ !cancelled() && needs.check.result == 'success' && (needs.changes.result != 'success' || needs.changes.outputs.rows != 'false') }}
    runs-on: ubuntu-latest
    timeout-minutes: 15
    steps:
      - uses: actions/checkout@PINNED
        with:
          persist-credentials: false
      - uses: actions/setup-go@PINNED
        with:
          go-version-file: go.mod
      - run: make rows-quick ROWS="1 2 3 4 5 6 7 8 9"
        timeout-minutes: 12
      - id: scrub
        if: failure()
        run: scripts/scrub.sh .lab/rows-raw .lab/rows-verdicts .lab/rows-*/*.log
      - uses: actions/upload-artifact@PINNED
        if: failure() && steps.scrub.outcome == 'success'
        with:
          name: rows-quick-failed
          path: |
            .lab/rows/
            .lab/rows-verdicts/
            .lab/rows-raw/
            .lab/rows-*/*.log
          include-hidden-files: true # .lab starts with a dot
          retention-days: 14
END
)
# rows_job FILE: the job rows of the workflow.
rows_job() {
  awk '/^  [^ #]/ { on = /^  rows:/ } on' "$1" | grep -vE '^ *(#|$)' | sed -E 's/@[0-9a-f]{40} *#.*$/@PINNED/'
}
# workflow_problems FILE: print what is wrong with the workflow.
workflow_problems() {
  local got parts n i jobs needed
  got=$(grep -E '(needs|if|RESULTS|TESTED|include|exclude|types|branches|branches-ignore|paths|paths-ignore|group|cancel-in-progress|ref|repository|matrix|max-parallel|AFFECTED|fetch-depth):|outputs\.|scripts/(affected|gate|scrub|tested)|id: scrub|run: make ' "$1" | grep -vE '^ *#')
  if [ "$got" != "$want" ]; then
    echo 'not the expected lines (< expected, > in the file):'
    diff <(echo "$want") <(echo "$got") || true
  fi
  got=$(rows_job "$1")
  if [ "$got" != "$want_rows" ]; then
    echo 'the job rows is not the expected one (< expected, > in the file):'
    diff <(echo "$want_rows") <(echo "$got") || true
  fi
  # A part that is missing from the matrix is a package that is never mutated, and nothing is red.
  parts=$(sed -n 's/^ *part: \[\(.*\)\]$/\1/p' "$1" | tr ',' '\n' | sed 's/^ *"//; s/"$//' | LC_ALL=C sort)
  n=$(grep -c '^part ' <<<"$parts" || true)
  [ "$n" -ge 1 ] && [ "$parts" = "$({ echo fuzz && for ((i = 1; i <= n; i++)); do echo "part $i $n"; done; } | LC_ALL=C sort)" ] ||
    echo "the matrix must hold fuzz and every 'part I N' once, it holds: $parts"
  # gate sees only the jobs it needs, and a failed job with continue-on-error looks passed to it.
  jobs=$(awk '/^jobs:/ { on = 1; next } on && /^  [^ #]/ { sub(/^  /, ""); sub(/:.*/, ""); print }' "$1" |
    grep -vx gate | LC_ALL=C sort)
  needed=$(sed -n '/^  gate:/,$ s/^    needs: \[\(.*\)\]$/\1/p' "$1" | tr -d ' ' | tr ',' '\n' | LC_ALL=C sort)
  [ "$jobs" = "$needed" ] || echo "gate needs [${needed//$'\n'/ }] but the jobs are [${jobs//$'\n'/ }]"
  ! grep -qE '^[^#]*continue-on-error' "$1" || echo 'continue-on-error makes a failed job pass'
}
workflow=.github/workflows/check.yml
problems=$(workflow_problems "$workflow")
[ -z "$problems" ] || { printf 'affected-test.sh: check.yml: %s\n' "$problems" >&2 && failed=1; }
# plant PROBLEM COMMAND...: COMMAND changes the workflow from standard input; PROBLEM must be reported.
plant() {
  local problem=$1 seen
  shift
  "$@" <"$workflow" >"$tmp/check.yml"
  seen=$(workflow_problems "$tmp/check.yml")
  grep -q -- "$problem" <<<"$seen" && return
  echo "affected-test.sh: line ${BASH_LINENO[0]}: a planted mistake in check.yml was not seen" >&2
  failed=1
}
plant 'the matrix' sed 's/"part 2 12", //'
plant 'the matrix' sed 's/, "part 12 12"//'
plant 'the matrix' sed 's/"part 3 12",/"part 2 12",/'
plant 'the matrix' sed 's/, "fuzz"//'
plant 'the matrix' sed 's/"part 1 12", "part 2 12", "part 3 12", "part 4 12", "part 5 12", "part 6 12", "part 7 12", "part 8 12", "part 9 12", "part 10 12", "part 11 12", "part 12 12", //'
plant 'expected lines' sed 's/^      fail-fast: false$/        exclude: [{part: fuzz}]/'
plant 'expected lines' sed 's/PART="[^"]*"/PART=fuzz/'
plant 'gate needs' awk '{ print } END { print "  extra:\n    runs-on: ubuntu-latest" }'
plant 'expected lines' sed "s/needs.check.result == 'success' \&\& //"
plant 'expected lines' sed 's/make rows-quick ROWS="[^"]*"/make help/'
plant 'gate needs' sed 's/, rows\]/]/'
plant 'expected lines' sed "s/ \&\& steps.scrub.outcome == 'success'//"
# The checkout of another commit would check that one, in any of the jobs.
plant 'expected lines' awk '{ print } /persist-credentials: false/ { print "          ref: main" }'
plant 'expected lines' awk '{ print } /persist-credentials: false/ { print "          repository: somebody/fork" }'
plant 'expected lines' sed 's/^    types: .*/    types: [labeled]/'
plant 'expected lines' sed 's/ && 1 || 10 }}$/ \&\& 1 || 20 }}/'
plant 'expected lines' sed 's/needs: \[changes, specs\]$/needs: changes/'
# main skips a job only for what tested-tree.sh said, and never the mutation tests.
plant 'expected lines' sed 's/^      mutants: .*/      mutants: "false"/'
plant 'expected lines' sed "s/^        if: github.event_name == 'push'/        if: always()/"
plant 'expected lines' sed 's/^      tested: .*/      tested: true/'
plant 'expected lines' sed 's/^          TESTED: .*/          TESTED: true/'
# shellcheck disable=SC2016 # the name of the variable as the workflow writes it
plant 'expected lines' sed 's/"\$GITHUB_SHA" |/HEAD |/'
plant 'expected lines' sed "s/outputs.check != 'false'/outputs.check == 'true'/"
plant 'expected lines' sed '/^    branches: /d'
# A run against another branch than main would pass for one that tested the files of main.
plant 'expected lines' awk '/^  pull_request:/ { on = 1 } on && /^    branches: / { on = 0; next } { print }'
plant 'expected lines' awk '{ print } /^  push:/ { print "    paths-ignore: [docs/**]" }'
plant 'expected lines' awk '{ print } /^  pull_request:/ { print "    paths-ignore: [docs/**]" }'
plant 'expected lines' sed '/^concurrency:/,/^  cancel-in-progress: /d'
plant 'expected lines' awk '{ print } /^  baseline:/ { print "    strategy:\n      matrix:\n        n: [1, 2, 3]" }'
plant 'expected lines' sed 's/make check$/make vet/'
plant 'expected lines' sed 's/make specs$/& || true/'
plant 'expected lines' sed 's/make baseline$/make help/'
plant 'the job rows' awk '/^  rows:/ { on = 1 } { print } on && /persist-credentials: false/ { print "          ref: main" }'
plant 'the job rows' sed 's/ 8 9"$/ 8"/'
plant 'the job rows' sed 's/make rows-quick/make rows/'
plant 'the job rows' sed '/^        timeout-minutes: 12$/d'
plant 'the job rows' sed 's|^            .lab/rows-raw/$|            .lab/|'
plant 'the job rows' sed 's|^            .lab/rows-\*/\*.log$|            .lab/rows-*/|'
plant 'the job rows' sed '/^            .lab\/rows-raw\/$/d'
plant 'the job rows' sed '/^            .lab\/rows-verdicts\/$/d'
plant 'the job rows' sed 's| .lab/rows-verdicts .lab| .lab|'
plant 'the job rows' sed '/include-hidden-files/d'
# On main everything is tried, and a pull request needs its history to say what it reaches.
plant 'expected lines' sed "s/github.event_name == 'pull_request' \&\& matrix.part/matrix.part/"
# shellcheck disable=SC2016 # the name of the variable as the workflow writes it
plant 'expected lines' sed 's/ \$AFFECTED"$/"/'
plant 'expected lines' sed '/fetch-depth: 0 # "affected"/d'
plant 'expected lines' sed 's/pull_request.base.sha, github/pull_request.head.sha, github/'
plant 'continue-on-error' sed 's/^    timeout-minutes: 15$/    continue-on-error: true/'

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
all_checks='fmt vet test coverage-test affected-test tested-tree-test short-runs-test held-test scrub-test evidence shellcheck check-text'
[ "$(checks Makefile)" = "$all_checks" ] || { echo "affected-test.sh: make check must run: $all_checks" >&2 && failed=1; }
for t in tested-tree-test short-runs-test held-test scrub-test evidence; do
  sed "/^check:/s/ $t//" Makefile >"$tmp/Makefile"
  [ "$(checks "$tmp/Makefile")" != "$all_checks" ] || { echo "affected-test.sh: a make check without $t was not seen" >&2 && failed=1; }
done

# The targets that test a script or the text have its name, and run it and nothing else. "evidence" runs
# the script of its name too, which is in lab/.
for script in scripts/{coverage-test,affected-test,tested-tree-test,short-runs-test,held-test,scrub-test,check-text}.sh lab/evidence.sh; do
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
