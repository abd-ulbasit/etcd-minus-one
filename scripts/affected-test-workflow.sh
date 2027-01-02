#!/usr/bin/env bash
# Check the lines and the jobs of .github/workflows/check.yml. scripts/affected-test.sh sources this and
# lends it "failed" and "tmp".
#
# It exists so that no file grows too long. If it were wrong, a job that is skipped, or that uploads the
# keys of a lab, would pass.
# shellcheck disable=SC2154,SC2034 # tmp and failed are those of scripts/affected-test.sh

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
      cluster: ${{ steps.pr.outputs.cluster }}
      cluster-scripts: ${{ steps.pr.outputs.cluster-scripts }}
      tested: ${{ steps.main.outputs.tested }}
          fetch-depth: 0 # the merge base is needed
        if: github.event.pull_request.draft == true
        run: scripts/affected-outputs.sh "$BASE" "$HEAD" | tee -a "$GITHUB_OUTPUT"
        if: github.event_name == 'push'
        run: scripts/tested-tree.sh "$GITHUB_REPOSITORY" "$GITHUB_SHA" | tee -a "$GITHUB_OUTPUT"
        if: github.event_name == 'pull_request'
        run: scripts/affected-outputs.sh "$BASE" "$HEAD" | tee -a "$GITHUB_OUTPUT"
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
    needs: changes
    if: ${{ !cancelled() && github.event.pull_request.draft != true }}
      NEEDED: ${{ github.event_name != 'push' && (needs.changes.result != 'success' || needs.changes.outputs.cluster != 'false') }}
      matrix:
        row: [1, 4, 5, 7]
      - if: env.NEEDED != 'true'
        if: env.NEEDED == 'true'
        if: env.NEEDED == 'true'
      - if: env.NEEDED == 'true'
        run: scripts/cluster-job.sh "$ROW" break twin
        if: failure() && env.NEEDED == 'true'
        if: failure() && env.NEEDED == 'true'
    needs: changes
    if: ${{ !cancelled() && github.event.pull_request.draft != true }}
      NEEDED: ${{ github.event_name != 'push' && (needs.changes.result != 'success' || needs.changes.outputs.cluster-scripts != 'false') }}
      - if: env.NEEDED != 'true'
        if: env.NEEDED == 'true'
        if: env.NEEDED == 'true'
      - if: env.NEEDED == 'true'
        run: lab/test-cluster.sh
    needs: [changes, check, specs, baseline, mutants, rows, cluster, cluster-scripts]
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
# The same of the job cluster, for the same reasons: .lab/ has keys of clusters too.
want_cluster=$(
  cat <<'END'
  cluster:
    needs: changes
    if: ${{ !cancelled() && github.event.pull_request.draft != true }}
    runs-on: ubuntu-24.04 # as in cluster.yml
    timeout-minutes: 35
    env:
      NEEDED: ${{ github.event_name != 'push' && (needs.changes.result != 'success' || needs.changes.outputs.cluster != 'false') }}
    strategy:
      fail-fast: false
      matrix:
        row: [1, 4, 5, 7]
    steps:
      - if: env.NEEDED != 'true'
        run: echo "nothing that a run in a cluster is made of or judged by has changed"
      - uses: actions/checkout@PINNED
        if: env.NEEDED == 'true'
        with:
          persist-credentials: false
      - uses: actions/setup-go@PINNED
        if: env.NEEDED == 'true'
        with:
          go-version-file: go.mod
      - if: env.NEEDED == 'true'
        timeout-minutes: 30
        env:
          ROW: ${{ matrix.row }}
          CLUSTER_QUICK: "1"
        run: scripts/cluster-job.sh "$ROW" break twin
      - uses: actions/upload-artifact@PINNED
        if: failure() && env.NEEDED == 'true'
        with:
          name: cluster-quick-failed-${{ matrix.row }}
          path: |
            .lab/cluster-runs/
            .lab/cluster-verdicts/
          include-hidden-files: true # .lab starts with a dot
          retention-days: 14
      - uses: actions/upload-artifact@PINNED
        if: failure() && env.NEEDED == 'true'
        with:
          name: cluster-quick-step-logs-${{ matrix.row }}
          path: ${{ runner.temp }}/step-logs/
          if-no-files-found: ignore
          retention-days: 14
END
)
# job_text NAME FILE: that job of the workflow.
job_text() {
  awk -v job="  $1:" '/^  [^ #]/ { on = $0 == job } on' "$2" | grep -vE '^ *(#|$)' | sed -E 's/@[0-9a-f]{40} *#.*$/@PINNED/'
}
# workflow_problems FILE: print what is wrong with the workflow.
workflow_problems() {
  local got parts n i jobs needed
  got=$(grep -E '(needs|if|RESULTS|TESTED|include|exclude|types|branches|branches-ignore|paths|paths-ignore|group|cancel-in-progress|ref|repository|matrix|max-parallel|AFFECTED|fetch-depth|NEEDED|row):|env\.NEEDED|outputs\.|scripts/(affected|gate|scrub|tested|cluster)|id: scrub|run: make |run: lab/' "$1" | grep -vE '^ *#')
  if [ "$got" != "$want" ]; then
    echo 'not the expected lines (< expected, > in the file):'
    diff <(echo "$want") <(echo "$got") || true
  fi
  got=$(job_text rows "$1")
  if [ "$got" != "$want_rows" ]; then
    echo 'the job rows is not the expected one (< expected, > in the file):'
    diff <(echo "$want_rows") <(echo "$got") || true
  fi
  got=$(job_text cluster "$1")
  if [ "$got" != "$want_cluster" ]; then
    echo 'the job cluster is not the expected one (< expected, > in the file):'
    diff <(echo "$want_cluster") <(echo "$got") || true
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
  echo "affected-test-workflow.sh: line ${BASH_LINENO[0]}: a planted mistake in check.yml was not seen" >&2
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
plant 'gate needs' sed 's/, rows, cluster,/, cluster,/'
plant 'gate needs' sed 's/, cluster-scripts\]/]/'
plant 'gate needs' sed 's/rows, cluster, /rows, /'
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
plant 'the job cluster' sed '/^            .lab\/cluster-runs\/$/d'
plant 'the job cluster' sed 's/^            .lab\/cluster-runs\/$/            .lab\//'
plant 'the job cluster' sed '/CLUSTER_QUICK/d'
plant 'the job cluster' sed '/^        timeout-minutes: 30$/d'
# A job of a cluster that a draft runs, that main does not pass, or that leaves its steps out where
# they are needed.
plant 'expected lines' sed 's/ \&\& github.event.pull_request.draft != true//'
# After check they would be skipped when it fails, and a mistake planted in the judge would not reach them.
plant 'expected lines' awk '/^  cluster:/ { on = 1 } on && /needs: changes/ { print "    needs: [changes, check]"; on = 0; next } { print }'
plant 'expected lines' sed "s/outputs.cluster != 'false'/outputs.cluster == 'true'/"
plant 'expected lines' sed "s/outputs.cluster-scripts != 'false'/outputs.cluster-scripts == 'true'/"
plant 'expected lines' sed "s/^        if: github.event_name == 'pull_request'$/        if: github.event.pull_request.draft == true/"
plant 'expected lines' sed 's/row: \[1, 4, 5, 7\]/row: [1, 4, 5]/'
# shellcheck disable=SC2016 # the name of the variable as the workflow writes it
plant 'expected lines' sed 's/"\$ROW" break twin$/"$ROW" break/'
plant 'expected lines' sed 's|run: lab/test-cluster.sh$|run: lab/test-cluster.sh quick|'
# On main everything is tried, and a pull request needs its history to say what it reaches.
plant 'expected lines' sed "s/github.event_name == 'pull_request' \&\& matrix.part/matrix.part/"
# shellcheck disable=SC2016 # the name of the variable as the workflow writes it
plant 'expected lines' sed 's/ \$AFFECTED"$/"/'
plant 'expected lines' sed '/fetch-depth: 0 # "affected"/d'
plant 'expected lines' sed 's/pull_request.base.sha, github/pull_request.head.sha, github/'
plant 'continue-on-error' sed 's/^    timeout-minutes: 15$/    continue-on-error: true/'
