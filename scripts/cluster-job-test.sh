#!/usr/bin/env bash
# Check scripts/cluster-job.sh and scripts/agree-cluster.sh, with stand-ins for run.sh, go, df and
# verdict, and the lines of .github/workflows/cluster.yml that decide what counts as evidence. It needs
# no Docker: "make check" runs it.
#
# It exists because these make the evidence and print into a public log. If they were wrong, a run from
# a checkout that was not clean, or from a machine that was too full, could become evidence, or an
# answer could be printed, and no job would be red.
# shellcheck disable=SC2016 # lines of the workflow, as it writes them
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/cluster-job-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
failed=0
fail() { echo "cluster-job-test.sh: line ${BASH_LINENO[0]}: $*" >&2 && failed=1; }

# A checkout with our two scripts and a stand-in for run.sh, which prints what a real one may.
tree=$tmp/tree
mkdir -p "$tree/scripts" "$tree/lab/cluster" "$tmp/bin"
cp lab/search.sh "$tree/lab/"
cp scripts/check-text.sh "$tree/scripts/" # search.sh reads its patterns
echo '.lab/' >"$tree/.gitignore"
cp scripts/cluster-job.sh scripts/agree-cluster.sh "$tree/scripts/"
cat >"$tree/lab/cluster/run.sh" <<'END'
#!/usr/bin/env bash
echo "machine: Docker has 1 MiB of memory, 2 GB of disk are free"
echo "row4-break: the cluster done in 44s"
echo "row4-break: failed: collecting" >&2
mkdir -p .lab/cluster-raw/row4-break-x.logs .lab/cluster-raw/row4-twin-x.logs
echo "the reason of collect" >.lab/cluster-raw/row4-break-x.logs/collecting.log
echo "ANSWER of run A" >.lab/cluster-raw/row4-break-x.logs/run-A.log
echo "row4-break: failed: run A" >&2
for step in "the steps of the row" judging; do
  echo "ANSWER of $step" >".lab/cluster-raw/row4-break-x.logs/${step// /-}.log"
  echo "row4-break: failed: $step" >&2
done
[ -z "${LEAK:-}" ] || echo "$LEAK" >>.lab/cluster-raw/row4-break-x.logs/run-A.log
# A log of a step that did not fail, and the network of the run.
echo "ANSWER of the twin" >.lab/cluster-raw/row4-twin-x.logs/judging.log
mkdir -p .lab/cluster-raw/row4-break-x
[ -n "${NO_WANT:-}" ] || echo '{"network": "172.18.0.0/16"}' >.lab/cluster-raw/row4-break-x/want.json
echo "The end of .lab/cluster-raw/row4-break-x.logs/run-A.log:" >&2
echo "ANSWER of run A" >&2
echo "cluster, row 4, break: accepted, see .lab/x.json"
echo "cluster, row 4, twin: refused, see .lab/y.json"
[ -z "${SAMPLER_STOPS:-}" ] || /bin/sleep 1
exit "${RUN_STATUS:-0}"
END
# go builds fits, which is a stand-in that says what it was given.
cat >"$tmp/bin/go" <<'END'
#!/usr/bin/env bash
while [ "$1" != -o ]; do shift; done
printf '#!/usr/bin/env bash\necho "fits got $*"\nexit "${FITS_STATUS:-0}"\n' >"$2" && chmod +x "$2"
END
printf '#!/bin/sh\nprintf "h\\n/ 1 2 70000 3 /\\n/x 1 2 60000 3 /x\\n"\n' >"$tmp/bin/df"
# The sampler waits with sleep. With SAMPLER_STOPS that fails, and the sampler ends.
printf '#!/bin/sh\n[ -z "$SAMPLER_STOPS" ] && exec /bin/sleep "$@"\nexit 1\n' >"$tmp/bin/sleep"
chmod +x "$tmp/bin/sleep" "$tmp/bin/go" "$tmp/bin/df" "$tree/lab/cluster/run.sh"
printf 'MemTotal: 9 kB\nMemAvailable: 8000 kB\n' >"$tmp/meminfo"
g() { git -C "$tree" -c user.name=test -c user.email=test -c commit.gpgsign=false "$@"; }
g init -q && g add -A && g commit -qm base

# job STATUS [NAME=VALUE...]: run the job for break and twin of row 4. It must end with STATUS.
job() {
  local want=$1 got=0
  shift
  rm -rf "$tree/.lab" "$tmp/runner" && mkdir -p "$tmp/runner" && : >"$tmp/output"
  (cd "$tree" && env PATH="$tmp/bin:$PATH" RUNNER_TEMP="$tmp/runner" GITHUB_OUTPUT="$tmp/output" \
    MEMINFO="$tmp/meminfo" "$@" scripts/cluster-job.sh 4 break twin) >"$tmp/out" 2>&1 || got=$?
  [ "$got" = "$want" ] || { fail "the job ended with $got, want $want"; cat "$tmp/out" >&2; }
}
says() { grep -qE -- "$1" "$tmp/out" || fail "the job does not say: $1"; }
silent() { ! grep -qE -- "$1" "$tmp/out" || fail "the job says: $1"; }
output() { [ "$(cat "$tmp/output")" = "$1" ] || fail "the output is $(cat "$tmp/output"), want $1"; }

job 0
output 'fits=true'
says "^fits got -log $tmp/runner/run.log -machine $tmp/runner/machine -runs .lab/cluster-runs 4:break 4:twin\$"
says '^row4-break: the cluster done in 44s$'
says '^the reason of collect$'
silent 'accepted|refused|ANSWER'
[ "$(head -n 1 "$tmp/runner/machine")" = '8000 60000' ] || fail "the sample is $(head -n 1 "$tmp/runner/machine")"
silent '::error::|sampler'
# A run that was refused or failed makes the job red, and says nothing more. fits is still asked.
job 2 RUN_STATUS=1
output 'fits=true'
says '^fits got'
silent 'accepted|refused|ANSWER'
# A machine that was too full and a number that is missing are both red, and told apart. Neither job's
# runs are named as evidence.
job 1 FITS_STATUS=1
output 'fits=false'
says '^::error::does not fit: '
silent 'cannot tell'
job 1 FITS_STATUS=1 RUN_STATUS=1
job 2 FITS_STATUS=2
output 'fits=false'
says '^::error::cannot tell: '
silent 'does not fit'
# A sampler that stopped is red too. It does not turn "does not fit" into "cannot tell".
job 2 SAMPLER_STOPS=1
output 'fits=false'
says 'the sampler of the machine stopped'
says '^::error::cannot tell: '
job 1 SAMPLER_STOPS=1 FITS_STATUS=1
says '^::error::does not fit: '
# The planted mistake: without the check, a job whose sampler stopped fits.
sed -i.bak 's/|| sampled=0$/|| true/' "$tree/scripts/cluster-job.sh" && rm "$tree/scripts/cluster-job.sh.bak"
g commit -qam planted
job 0 SAMPLER_STOPS=1
output 'fits=true'
cp scripts/cluster-job.sh "$tree/scripts/" && g commit -qam back
# The tree has to be clean right before the build: else Go marks every commit "-modified".
echo new >"$tree/out.log"
job 2
says 'the checkout is not clean'
silent 'the cluster done'
output ''
rm "$tree/out.log"
echo more >>"$tree/.gitignore"
job 2
says 'the checkout is not clean'
g checkout -q .gitignore
# The planted mistake: without the check, the dirty tree goes through.
sed -i.bak 's/^\[ -z "$changed" \] ||/true ||/' "$tree/scripts/cluster-job.sh" && rm "$tree/scripts/cluster-job.sh.bak"
g commit -qam planted && echo new >"$tree/out.log"
job 0
silent 'the checkout is not clean'
rm "$tree/out.log" && cp scripts/cluster-job.sh "$tree/scripts/" && g commit -qam back

# The logs of the failed steps that hold answers go into a folder for the upload, and no other log.
kept() { (cd "$tmp/runner" && find step-logs -type f 2>/dev/null | LC_ALL=C sort | tr '\n' ' '); }
all='step-logs/break/judging.log step-logs/break/run-A.log step-logs/break/the-steps-of-the-row.log '
job 0
[ "$(kept)" = "$all" ] || fail "the logs for the upload are: $(kept)"
says '^row4-break: the log of run-A goes into a folder for the upload$'
silent ANSWER
# An address of the network of the run may go up.
job 0 LEAK="from 172.18.0.2"
[ "$(kept)" = "$all" ] || fail "the logs for the upload are: $(kept)"
# What lab/collect.sh would refuse does not. It is put together here, as scripts/check-text.sh looks at
# this file too. The log names the file and the kind, never what was found.
token=$(printf 'gh%s_%s' p 0123456789abcdefghij0123456789)
key=$(printf -- '-----BEGIN %s KEY-----' PRIVATE | base64)
for leak in "address 203.0.113.7" "token or private key $token" "base64 of a PEM block $key"; do
  kind=${leak% *} what=${leak##* }
  job 0 LEAK="$what"
  [ "$(kept)" = "${all/step-logs\/break\/run-A.log /}" ] || fail "with a $kind the logs are: $(kept)"
  says '^row4-break: the log of run-A is not uploaded:$'
  says "^run-A.log:2: $kind\$"
  ! grep -qF -- "$what" "$tmp/out" || fail "the job printed the $kind"
done
# Run A comes before the cluster, so a run that fails there has no want.json. No address may go up then.
job 0 NO_WANT=1 LEAK="from 172.18.0.2"
[ "$(kept)" = "${all/step-logs\/break\/run-A.log /}" ] || fail "without want.json the logs are: $(kept)"
# The planted mistakes: without the search the token goes up, and without the look for "failed" the log
# of a step that did not fail does.
sed -i.bak 's/if \[ "$found" -ne 0 \]; then/if false; then/' "$tree/scripts/cluster-job.sh" && rm "$tree/scripts/cluster-job.sh.bak"
g commit -qam planted
job 0 LEAK="$token"
[ "$(kept)" = "$all" ] || fail "the planted search did not let the token through: $(kept)"
cp scripts/cluster-job.sh "$tree/scripts/"
sed -i.bak 's/^    ! grep -qxF .* || keep_log/    keep_log/' "$tree/scripts/cluster-job.sh" && rm "$tree/scripts/cluster-job.sh.bak"
g commit -qam planted
job 0
[[ $(kept) == *step-logs/twin/judging.log* ]] || fail "the planted loop did not take the log of the twin: $(kept)"
cp scripts/cluster-job.sh "$tree/scripts/" && g commit -qam back

# The last job. verdict is a stand-in: it writes its file and prints its one line and more.
cat >"$tmp/verdict" <<'END'
#!/usr/bin/env bash
# agree -o FILE -rules DIR ROW FOLDER...
[ "${NO_CLUSTER:-0}" = "$6" ] || echo "cluster, row $6, all variants: ${SAYS:-accepted}, see $3"
echo "ANSWER on the screen"
echo "ANSWER on stderr" >&2
echo "$@" >"$3"
[ "$6" != "${BAD_ROW:-0}" ] || exit "${BAD_STATUS:-1}"
END
# agree STATUS [NAME=VALUE...]
agree() {
  local want=$1 got=0
  shift
  rm -rf "$tree/.lab" && mkdir -p "$tree/.lab/bin" "$tree/.lab/kube-prometheus-stack-1" "$tree/.lab/all/runs"
  cp "$tmp/verdict" "$tree/.lab/bin/verdict" && chmod +x "$tree/.lab/bin/verdict"
  mkdir "$tree/.lab/all/runs/row4-break-a" "$tree/.lab/all/runs/row4-clean-c" "$tree/.lab/all/runs/row4-twin-b"
  (cd "$tree" && env "$@" scripts/agree-cluster.sh .lab/all) >"$tmp/out" 2>&1 || got=$?
  [ "$got" = "$want" ] || { fail "agree ended with $got, want $want"; cat "$tmp/out" >&2; }
}
agree 0
for row in 1 4 5 7; do says "^cluster, row $row, all variants: accepted"; done
silent ANSWER
grep -q -- '-rules .lab/kube-prometheus-stack-1 4 .lab/all/runs/row4-break-a .lab/all/runs/row4-clean-c .lab/all/runs/row4-twin-b$' \
  "$tree/.lab/all/row4.json" || fail "verdict was asked: $(cat "$tree/.lab/all/row4.json")"
agree 1 BAD_ROW=1
says '^cluster, row 7, all variants'
agree 1 BAD_ROW=7 BAD_STATUS=2
says 'row 7: verdict gave no verdict'
silent ANSWER
# Of a row without a folder verdict says nothing about a cluster. The log must still name the row.
agree 1 NO_CLUSTER=5 BAD_ROW=5
says 'row 5: no run of a cluster was there'

# The workflow cannot be run here. So the whole of it, without comments, blank lines and the versions of
# the actions (dependabot changes those), must be the copy beside this script, as for rows.yml.
workflow=.github/workflows/cluster.yml
want=$(cat scripts/cluster-job-workflow.yml)
plain() { grep -vE '^ *(#|$)' "$1" | sed -E 's/@[0-9a-f]{40} *#.*$/@PINNED/'; }
[ "$(plain "$workflow")" = "$want" ] ||
  { fail 'cluster.yml is not scripts/cluster-job-workflow.yml (< expected, > in the file):' && diff <(echo "$want") <(plain "$workflow") >&2 || true; }
# plant SED: the changed workflow must not pass for the copy.
plant() {
  sed "$1" "$workflow" >"$tmp/cluster.yml"
  ! cmp -s "$workflow" "$tmp/cluster.yml" || fail "the plant $1 changed nothing"
  [ "$(plain "$tmp/cluster.yml")" != "$want" ] || fail "the plant $1 was not seen"
}
plant 's/repeat: \[1, 2, 3\]/repeat: [1, 2]/'
plant 's/row: \[1, 4, 5, 7\]/row: [1, 4, 5]/'
plant 's/break twin clean$/break twin/'
plant 's/"$ATTEMPT" = 1/"$ATTEMPT" != 0/'
plant 's|refs/heads/main|refs/heads/other|'
plant "s/'not-evidence'/'cluster-runs'/"
plant 's|path: .lab/cluster-runs/|path: .lab/|'
plant 's/pattern: cluster-runs-\*/pattern: "*"/'
plant 's/^  workflow_dispatch:/  push:/'
plant 's/^      fail-fast: false/      max-parallel: 2/'
# A refused run that is not uploaded, or that nobody judges, would be gone without a trace.
plant 's/!cancelled() && github.run_attempt == 1/success()/'
plant '/needs.run.result/d'
plant '/include-hidden-files/d'
plant 's/retention-days: 90/retention-days: 1/'
plant 's/exit 1; /exit 0; /'
plant '/merge-multiple/d'
plant '/timeout-minutes: 55/d'
plant 's/contents: read/contents: write/'
plant 's|^\( *\)run: scripts/agree-cluster.sh .*|&; cat .lab/all/row*.json|'
plant 's/persist-credentials: false/ref: other-branch/'
plant 's|path: ${{ runner.temp }}/step-logs/break/|path: .lab/cluster-raw/|'

# The guards of the workflow are one line of shell each, so they can be run.
# guard STATUS WORD NAME=VALUE: every guard that names WORD must end with STATUS.
guard() {
  local script found=0 status
  while IFS= read -r script; do
    found=$((found + 1)) status=0
    env "$3" bash -ec "$script" >/dev/null 2>&1 || status=$?
    [ "$status" -eq "$1" ] || fail "with $3 a guard ended with $status, want $1"
  done < <(sed -n "s/^ *run: '\(.*\"\$$2\".*\)'\$/\1/p" "$workflow")
  [ "$found" -gt 0 ] || fail "no step of the workflow looks at $2"
}
guard 0 REF REF=refs/heads/main
guard 1 REF REF=refs/heads/main2
guard 0 ATTEMPT ATTEMPT=1
guard 1 ATTEMPT ATTEMPT=2
exit "$failed"
