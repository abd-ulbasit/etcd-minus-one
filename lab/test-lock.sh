#!/usr/bin/env bash
# Check take_lock of lab/env.sh. lab/test.sh sources this and lends it "fail" and T.
#
# It exists because the lock of a run once let two runs into one folder: "mkdir" does not refuse the second
# of two callers on every system. If it were wrong, two runs could write one folder, and be judged as one.
# shellcheck disable=SC2154 # T is that of lab/test.sh

# Two callers at the same moment, many times, because one round can go well by luck.
rounds=300
for ((i = 0; i < rounds; i++)); do
  (! take_lock "$T/lock.$i" || : >"$T/got-a.$i") &
  (! take_lock "$T/lock.$i" || : >"$T/got-b.$i") &
  wait
done
for ((i = 0; i < rounds; i++)); do
  [ -e "$T/got-a.$i" ] || [ -e "$T/got-b.$i" ] || fail "round $i: nobody got a free lock"
  { [ ! -e "$T/got-a.$i" ] || [ ! -e "$T/got-b.$i" ]; } || fail "round $i: two callers got one lock"
done
rm -f "$T"/got-* "$T"/lock.*

# A folder of that name is a lock too: run.sh made folders before.
mkdir "$T/lock"
! take_lock "$T/lock" || fail "a lock that is a folder was taken"
rmdir "$T/lock"
