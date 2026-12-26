#!/usr/bin/env bash
# Run rows of the table and judge them. Usage: lab/rows.sh ROW:VARIANT..., as in lab/rows.sh 2:break 2:twin
# Each run does run A, then run B, is collected into .lab/rows/rowROW-VARIANT-ID and judged by
# "verdict run". For rows 2 to 9 the verdict goes into .lab/rows-verdicts/ and only "accepted" or
# "refused" is printed, so that the answers can be predicted first. Runs go side by side, each in its
# own folders and on its own four ports from PORT_BASE (17300 by default). Every run has one
# kube-apiserver. ROWS_MINUTES is the time from the row's last step to the restart, 20 by default.
# ROWS_QUICK=1 cleans up history every 20 seconds (not for row 9), which no evidence may do. ROWS_OUT
# moves the results, ROWS_NAME the folders under .lab/. ROWS_ROW1=1 is lab/row1.sh: row 1 alone, with the
# names it has always had.
#
# It exists so that a whole row is one command. If it were wrong, a run could be judged under another
# row's flag, an answer could be printed before anybody has predicted it, or a step could fail and
# still leave something that looks like a run.
set -euo pipefail
# shellcheck source=lab/env.sh
source "$(dirname "$0")/env.sh"
self=$ROOT/lab/rows.sh
caller=rows minutes_name=ROWS_MINUTES since="row's last step"
[ -z "${ROWS_ROW1:-}" ] || caller=row1 minutes_name=ROW1_MINUTES since=delete
name=${ROWS_NAME:-$caller}
minutes=${ROWS_MINUTES:-20}
bin=$LAB/$name-bin

# The two commands that run inside lab/run.sh, while its servers are up. Only row 7 stops etcd, and
# only in its break and its twin. sh runs these commands, hence the quotes around the paths.
case ${1:-} in
  in-a | in-b) # RAW ROW VARIANT
    etcd=()
    [ "$3" != 7 ] || [ "$4" = clean ] || etcd=(-etcd-command "'$ROOT/lab/etcd.sh'")
    if [ "$1" = in-a ]; then # etcd's test client
      exec "$bin/judge" -endpoint "127.0.0.1:$MINUS_PORT" -data-dir "$RUN/etcd-data" \
        -save "$2/a/saved" -run "$RUN_ID" ${etcd[@]+"${etcd[@]}"} -row "$3" -variant "$4"
    fi
    exec "$bin/observe" -server "https://127.0.0.1:$API_PORT" -pki "$RUN/pki" -out "$2/b" -run "$RUN_ID" \
      ${etcd[@]+"${etcd[@]}"} -row "$3" -variant "$4" -minutes "$minutes" \
      -restart-command "'$ROOT/lab/apiserver.sh' restart" ;;
esac

# flags_of ROW VARIANT: what minus gets in both runs. This list is our own and not read from
# internal/rows, which is the judge's: it compares the flags in the log of minus with its own.
# shellcheck disable=SC2329 # run_part calls it
flags_of() {
  local flag="" key=/registry/configmaps/default/ghost
  case $1 in
    1) flag=-skip-change=DELETE:$key ;;
    2) flag=-swap-change=UPDATE:$key ;;
    3) flag=-double-change=CREATE:$key ;;
    4) flag=-early-progress=CREATE:$key ;;
    5) flag=-drop-condition=UPDATE:$key ;;
    6) flag=-lose-write=CREATE:$key ;;
    7) ;; # no flag: its twin differs in the second stop of etcd
    8) flag=-answer-compacted=/registry/configmaps/ ;;
    9) flag=-stale-read=UPDATE:$key ;;
  esac
  [ "$2" != clean ] || flag=""
  [ "$2" != twin ] || [ -z "$flag" ] || flag="$flag -late=2s"
  echo "$flag"
}

refuse() { echo "lab/$caller.sh: $1" >&2; exit 2; }
if [ $# -eq 0 ]; then
  refuse 'usage: lab/rows.sh ROW:VARIANT..., or make rows ROWS="2 5" (break, twin and clean: 3 API servers a row) or make rows-quick ROWS="2 5" (break and twin: 2 a row)'
fi
# All of them before anything starts.
seen=" "
for pair in "$@"; do
  [[ $pair =~ ^[1-9]:(break|twin|clean)$ ]] || refuse "$pair: want ROW:VARIANT, a row from 1 to 9 and break, twin or clean"
  [ "$caller" != row1 ] || [ "${pair%:*}" = 1 ] || refuse "$pair: only row 1 goes with ROWS_ROW1"
  [[ $seen != *" $pair "* ]] || refuse "$pair is there twice: two runs would share a folder"
  seen="$seen$pair "
done
# Now, not when cmd/observe reads it after run A and the start of the API server.
[[ $minutes =~ ^[1-9][0-9]*$ ]] || refuse "$minutes_name $minutes: want a whole number, at least 1"
port=${PORT_BASE:-17300}
[ $((port + 4 * $# - 1)) -le 65535 ] || refuse "PORT_BASE $port: there are no four ports for each of $# runs"
quick=${ROWS_QUICK:-}
[ -n "$quick" ] || [ -z "${COMPACTION+set}" ] ||
  refuse "COMPACTION is set: a full run cleans up history every 5 minutes, unset it"
# A single port or a flag left in the shell would change what runs, or make two runs collide.
unset ETCD_PORT ETCD_PEER_PORT MINUS_PORT API_PORT RUN_NAME RUN_ID MINUS_FLAGS COMPACTION MINUS_BIN
# Often enough that row 8 finds its page gone in a run of a few minutes. "one" leaves row 9 out.
[ -z "$quick" ] || export COMPACTION=20s
out=${ROWS_OUT:-$LAB/$caller}

notes() {
  [ "$minutes" -ge 20 ] ||
    echo "This run is too short to count: $minutes minutes from the $since to the restart, not 20. It is not evidence."
  [ -z "$quick" ] ||
    echo "A quick run: history is cleaned up every 20 seconds, not every 5 minutes (row 9: every 5). Not evidence."
}

end_of() { echo "The end of ${1#"$ROOT"/}:" >&2; tail -n 15 "$1" >&2; }

# step LOG WHAT COMMAND...: run it with its output in LOG, and say how long it took. COMMAND runs
# under "if", where set -e does not work: it must chain its parts with &&. The log of run B holds what
# Kubernetes answered, so for rows 2 to 9 only its name is shown.
step() {
  local into=$1 what=$2 start=$SECONDS
  shift 2
  echo "$tag: $what started" >&2
  if "$@" >>"$into" 2>&1; then
    echo "$tag: $what done in $((SECONDS - start))s" >&2
    return 0
  fi
  echo "$tag: $what failed after $((SECONDS - start))s." >&2
  if [ "$what" = "run B" ] && [ "$row" != 1 ]; then
    echo "The log is ${into#"$ROOT"/}" >&2
  else
    end_of "$into"
  fi
  echo "$tag: nothing was collected. What there is stays in ${raw#"$ROOT"/} and .lab/$name-$tag-*" >&2
  exit 1
}

# run_part a|b PORT MODE: one of the two runs, under the flags of the row.
# shellcheck disable=SC2329 # run_a and run_b call it
run_part() {
  local flags
  flags=$(flags_of "$row" "$variant")
  env RUN_NAME="$name-$tag-$1" PORT_BASE="$2" RUN_ID="$id" MINUS_BIN="$bin/minus" ${flags:+"MINUS_FLAGS=$flags"} \
    "$ROOT/lab/run.sh" "$3" "$self" "in-$1" "$raw" "$row" "$variant"
}
# shellcheck disable=SC2329 # step calls run_a and run_b
run_a() { run_part a "$1" etcd && cp "$LAB/$name-$tag-a/minus.jsonl" "$raw/a/"; }
# shellcheck disable=SC2329
run_b() { run_part b "$1" all && cp "$LAB/$name-$tag-b/"{minus.jsonl,apiserver-1.log,apiserver-2.log} "$raw/b/"; }

# judge DIR: the verdict to stdout for row 1, which is public, and into a file for the others.
judge() {
  local status=0 file=$LAB/$name-verdicts/$tag-$id.txt into=()
  [ "$row" = 1 ] || into=(-o "${file#"$ROOT"/}")
  # stderr goes to the log: etcd's validator prints a long diff there.
  "$bin/verdict" run ${into[@]+"${into[@]}"} "${1#"$ROOT"/}" 2>>"$log" || status=$?
  if [ "$row" != 1 ] && [ ! -f "$file" ]; then
    echo "$tag: no verdict was given." >&2
    end_of "$log"
  fi
  echo "the run is in ${1#"$ROOT"/}"
  return "$status"
}

# one ROW:VARIANT PORT: the whole of one run. Progress goes to stderr, the verdict to stdout.
one() {
  local row=${1%:*} variant=${1#*:} tag id raw log dest
  tag=row$row-$variant
  [ "$caller" != row1 ] || tag=$variant
  # Row 9 reads ghost as it was before the update, in a quick run about 35 seconds after ghost was
  # created. With 20 seconds, an API server that was slow to start has had that history cleaned up by
  # then, the read is refused and the run fails. Row 9 needs no clean-up, so it keeps the 5 minutes.
  [ "$row" != 9 ] || unset COMPACTION
  id=$(openssl rand -hex 6)
  raw=$LAB/$name-raw/$tag-$id
  log=$raw.log
  dest=$out/$tag-$id
  mkdir -p "$raw/a" "$raw/b"
  # Written before anything starts: it says what the run was meant to be, not how it came out.
  printf '{"row": %s, "variant": "%s", "run": "%s"}\n' "$row" "$variant" "$id" >"$raw/want.json"
  step "$log" "run A" run_a "$2"
  step "$raw-b.log" "run B" run_b "$2"
  step "$log" "collecting" "$ROOT/lab/collect.sh" "$raw" "$dest"
  rm -rf "$raw"
  judge "$dest"
}

cd "$ROOT" # so that the verdict names folders from here, without a home path
what="rows ($*)"
if [ "$caller" = row1 ]; then variants=("${@#1:}") && what="row 1 (${variants[*]})"; fi
echo "$what, $minutes minutes from the $since to the restart"
notes
"$ROOT/lab/fetch.sh" envtest # once, not once for each run
mkdir -p "$bin" "$LAB/$name-raw" "$LAB/$name-verdicts"
go build -o "$bin/" ./cmd/judge ./cmd/observe ./cmd/verdict
go build -o "$bin/minus" ./cmd/minus # once: lab/run.sh would build it for each run
[[ $(go version -m "$bin/verdict") == *vcs.revision* ]] ||
  echo "These programs carry no commit (Go leaves it out in a linked worktree). verdict agree will refuse these runs."

# Each run is at the head of its own process group, as in lab/run.sh, so that stopping this script
# reaches all that it has started. lab/run.sh then stops its servers.
printed=$(mktemp -d "$LAB/$name-raw/out.XXXXXX")
pids=()
interrupted=0
# shellcheck disable=SC2329 # the trap calls it
stop() {
  interrupted=1
  local pid
  for pid in ${pids[@]+"${pids[@]}"}; do kill -TERM -- "-$pid" 2>/dev/null || true; done
}
trap stop HUP INT TERM
i=0
for pair in "$@"; do
  set -m
  (trap 'exit 143' HUP INT TERM; one "$pair" $((port + 4 * i))) >"$printed/$i" &
  pids+=($!)
  set +m
  i=$((i + 1))
  [ "$interrupted" -eq 0 ] || break
done
failed=0
for i in "${!pids[@]}"; do
  # A signal can be missed: a shell that is just starting its next program gets it, the program does
  # not, and the shell acts only when that program has ended. So it is sent again until the run is gone.
  while kill -0 "${pids[i]}" 2>/dev/null; do
    [ "$interrupted" -eq 0 ] || stop
    sleep 1 || true # Ctrl-C ends the sleep too
  done
  status=0
  wait "${pids[i]}" || status=$?
  [ "$status" -eq 0 ] || failed=1
  [ ! -s "$printed/$i" ] || { echo; cat "$printed/$i"; }
done
rm -rf "$printed"
echo
notes
if [ "$interrupted" -ne 0 ]; then
  echo "lab/$caller.sh: stopped by a signal, nothing collected from the unfinished variants, files are in .lab/$name-raw" >&2
  exit 130
fi
exit "$failed"
