# shellcheck shell=bash
# The signals and the readers that go away, for lab/test-cluster-run.sh, which sources this.
#
# It exists because these are the ways out that nobody tries by hand. If run.sh were wrong in one, a
# cluster would stay behind, or a run would go on after Ctrl-C.
# shellcheck disable=SC2154 # the variables are those of lab/test-cluster-run.sh
# --- a signal, in each step ---
# stopped SIG STEP: SIG to run.sh while STEP runs. Status 130, nothing collected, nothing left.
stopped() {
  local pid status=0 end
  rm -rf "$W" "$TREE/.lab" && mkdir -p "$W"
  set -m
  (cd "$TREE" && exec env PATH="$T/bin:$PATH" W="$W" PORT_BASE=17500 HOLD="$2" "$run" 4:break 4:twin) >"$T/out" 2>&1 &
  pid=$!
  set +m
  end=$((SECONDS + 60))
  until [ "$(find "$W" -name "held-$2-*" | wc -l)" -eq 2 ]; do
    if [ "$SECONDS" -ge "$end" ] || ! kill -0 "$pid" 2>/dev/null; then
      cat "$T/out" >&2
      kill -TERM "$pid" 2>/dev/null
      bad "both runs never got to $2"
    fi
    sleep 0.1
  done
  kill "-$1" "$pid"
  while kill -0 "$pid" 2>/dev/null; do
    [ "$SECONDS" -lt "$end" ] || { kill -9 -- "-$pid"; cat "$T/out" >&2; bad "still running after $1 in $2"; }
    sleep 0.1
  done
  wait "$pid" || status=$?
  [ "$status" -eq 130 ] || { cat "$T/out" >&2; bad "$1 in $2: exit $status, want 130"; }
  silent "accepted"
  said "row4-break: stopped by a signal while"
  said "row4-twin: stopped by a signal while"
  [ -z "$(find "$TREE/.lab" -path '*cluster-verdicts/*')" ] || bad "a verdict was given after a signal in $2"
  nothing_left
}
# A script's background job starts with SIGINT ignored, and bash can then not trap it.
bash -c 'trap "exit 0" INT; kill -INT $$; exit 1' || bad "SIGINT is ignored here: start this test in the foreground"
for step in runA up version alerts-start client alerts-stop ask-etcd stop-kubelet stop-apiserver chmod down \
  collect; do
  stopped TERM "$step"
done
# The same with the second run 3 s ahead of the first: both must get the signal, not one after the other.
cp "$T/common.sh" "$T/common.whole"
slow_break() {
  # shellcheck disable=SC2016 # a line of the stand-ins
  sed -e 's/^  tag=$(tag_of "$2")$/  tag=$(tag_of "$2"); [ "$1:$tag" != "${HOLD:-}:4:break" ] || \/bin\/sleep 3/' \
    "$T/common.whole" >"$T/common.sh"
  ! cmp -s "$T/common.whole" "$T/common.sh" || bad "could not slow one run down"
  stopped TERM "$1"
  cp "$T/common.whole" "$T/common.sh"
}
for step in alerts-stop down collect; do slow_break "$step"; done
stopped QUIT up
stopped INT client
stopped HUP up

# held_run PAIR: start it in the background, output to $T/into, and wait until its client is held.
held_run() {
  rm -rf "$W" "$TREE/.lab" && mkdir -p "$W"
  set -m
  (cd "$TREE" && exec env PATH="$T/bin:$PATH" W="$W" PORT_BASE=17500 HOLD="${HELD:-client}" "$run" "$1") >"$T/into" 2>&1 &
  pid=$!
  set +m
  local end=$((SECONDS + 60))
  until [ -e "$W/held-${HELD:-client}-${1/:/-}" ]; do
    if [ "$SECONDS" -ge "$end" ] || ! kill -0 "$pid" 2>/dev/null; then bad "the run never got to ${HELD:-client}"; fi
    sleep 0.1
  done
}
# gone_within: the run ends, and nothing of it is left.
gone_within() {
  local end=$((SECONDS + 60))
  while kill -0 "$pid" 2>/dev/null || pgrep -f "$T/tree" >/dev/null; do
    [ "$SECONDS" -lt "$end" ] || break
    sleep 0.1
  done
  wait "$pid" 2>/dev/null || true
  nothing_left
}
# unread: the reader of the output dies, as tee does at Ctrl-C, and then the signal comes.
unread() {
  rm -f "$T/into" && mkfifo "$T/into"
  cat "$T/into" >/dev/null &
  local reader=$!
  held_run 4:break
  kill "$reader" && { wait "$reader" 2>/dev/null || true; }
  kill -TERM "$pid"
  gone_within
  rm -f "$T/into"
}
unread
# piped: the reader goes away by itself, as head does, with the cluster made. No signal comes.
piped() {
  rm -rf "$W" "$TREE/.lab" && mkdir -p "$W"
  (cd "$TREE" && env PATH="$T/bin:$PATH" W="$W" PORT_BASE=17500 "$run" 4:break 2>&1) | head -n 6 >/dev/null || true
  grep -q "^up 4:break" "$W/calls" || bad "the cluster was never made"
  nothing_left
}
piped
# burst N: N times, many signals at once to the run, so that one comes just as it begins to clean up.
burst() {
  local child
  for _ in $(seq "$1"); do
    rm -f "$T/into"
    held_run 4:break
    for child in $(pgrep -P "$pid"); do
      for _ in {1..20}; do kill -TERM -- "-$child" 2>/dev/null || break; done
    done
    gone_within
  done
}
burst 5

# failed_unread: the reader dies, and then a step fails, so that the end of its log goes to nobody.
failed_unread() {
  rm -f "$T/into" && mkfifo "$T/into"
  cat "$T/into" >/dev/null &
  local reader=$! group
  HELD=version held_run 4:break
  group=$(pgrep -P "$pid" | head -n 1)
  kill "$reader" && { wait "$reader" 2>/dev/null || true; }
  pkill -KILL -g "$group" -x sleep # the stand-in of that step fails, and not as one ends at a signal of ours
  gone_within
  rm -f "$T/into"
}
failed_unread

# Does this bash skip the trap on EXIT of a subshell that SIGPIPE kills, as that of a Mac (3.2) does?
# Only there is "trap '' PIPE" needed: elsewhere that line gone is no mistake to catch.
dies_without_its_trap() {
  rm -f "$T/probe"
  # shellcheck disable=SC2016 # the inner bash expands it
  bash -c 'trap : EXIT; (trap ": >\"$0\"" EXIT; /bin/sleep 0.3; echo; :)' "$T/probe" | true || true
  [ ! -e "$T/probe" ]
}

signal_plants() {
  # shellcheck disable=SC2016 # lines of run.sh
  {
    broken 's/^    running=1$/    running=1; [ "$i" -eq 0 ] || continue/' "the output says: accepted|still running" \
      slow_break alerts-stop
    cp "$T/common.whole" "$T/common.sh"
    broken "s/trap 'trap \"\" HUP INT QUIT TERM; exit 143' HUP INT QUIT TERM/trap '' HUP INT QUIT TERM/" \
      "does not say: row4-break: stopped" stopped TERM client
    broken "s/trap 'trap \"\" HUP INT QUIT TERM; exit 143' HUP INT QUIT TERM/trap 'exit 143' HUP INT QUIT TERM/" \
      "left behind|lock is left" burst 30
    broken 's/^trap stop HUP INT QUIT TERM$/trap stop HUP INT TERM/' "want 130|still running" stopped QUIT up
    broken 's/say "$tag: stopped by a signal while $doing"/echo "$tag: stopped" >\&2/' "left behind|lock is left" unread
    # The tail of a Mac ends with 0 when it cannot write, that of Linux with 1.
    if ! (trap '' PIPE; { /bin/sleep 0.3; tail -n 1 "$T/common.sh"; } 2>/dev/null | true; exit "${PIPESTATUS[0]}"); then
      broken 's/tail -n 15 "$log" >&2 || true$/tail -n 15 "$log" >\&2/' "left behind|lock is left" failed_unread
    fi
    if dies_without_its_trap; then
      broken "/^trap '' PIPE/d" "left behind|lock is left" piped
    else
      echo "no plant for piped: this bash runs its trap on EXIT also when SIGPIPE kills it"
    fi
  }
}
