# shellcheck shell=bash
# The ways out of lab/test-cluster.sh. Sourced by it.
#
# It exists because the test runs much of itself side by side, in process groups of its own, which a
# signal to the test does not reach. If it were wrong, the test would give back its lock while half of
# it still runs, and the next run would meet it.

# below PID...: these processes and all that they started, without those that have ended. An empty
# answer of ps is no answer (a signal can end it, see command_of in lab/env.sh): ask again, for 10 s.
below() {
  local all end=$((SECONDS + 10))
  until all=$(ps -A -o pid= -o ppid= -o stat=) && [ -n "$all" ]; do
    [ "$SECONDS" -lt "$end" ] || return 1
    sleep 0.1 || true
  done
  awk -v roots="$*" '
    BEGIN { n = split(roots, r, " "); for (i = 1; i <= n; i++) root[r[i]] = 1 }
    { parent[$1] = $2; if ($3 !~ /^Z/) runs[$1] = 1 }
    END { for (p in runs) for (q = p; q in parent && q > 1; q = parent[q]) if (q in root) { print p; break } }' <<<"$all"
}

# end_started: end all that this shell started, and wait for it. Each is stopped first, so that none
# can start another, or lose its parent, while the list is made.
end_started() {
  local seen=" " new=1 pid list left end
  while [ -n "$new" ]; do
    new=""
    list=$(below $$) || return 1
    for pid in $list; do
      [ "$pid" != $$ ] && [[ $seen != *" $pid "* ]] || continue
      kill -STOP "$pid" 2>/dev/null || continue # the programs of "below" itself have ended
      seen+="$pid " new=1
    done
  done
  [ "$seen" != " " ] || return 0
  # shellcheck disable=SC2086 # a list of numbers
  { kill -TERM $seen && kill -CONT $seen; } 2>/dev/null || true
  # An up.sh now removes its cluster. What ignores SIGTERM, or takes over 10 s, is killed.
  end=$((SECONDS + 10))
  while true; do
    # shellcheck disable=SC2086
    left=$(below $seen) || return 1
    [ -n "$left" ] || return 0
    # shellcheck disable=SC2086
    [ "$SECONDS" -lt "$end" ] || kill -KILL $left 2>/dev/null || true
    sleep 0.1
  done
}

# leave STATUS: the one way out, after a pass, a failure or a signal.
# shellcheck disable=SC2154 # T, LAB and lock are those of lab/test-cluster.sh
leave() {
  trap '' HUP INT QUIT TERM
  set +e +m
  end_started || {
    echo "lab/test-cluster.sh: ps says nothing, so some of the test may run on. Remove .lab/test-cluster.lock when it has ended" >&2
    exit 1
  }
  $at_end
  rm -rf "$T" "$LAB/cluster-tc-q.lock" "$lock"
  exit "$1"
}
at_end=: # what the real test sets: it takes its clusters away
