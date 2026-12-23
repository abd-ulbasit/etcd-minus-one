# shellcheck shell=bash
# The changes that scripts/mutants.sh makes itself, and what the compiler and the tests say about each.
# gremlins does not say all of it: it skips what has no coverage, counts a mutant that does not compile
# as killed, and only changes operators. If this were wrong, a mutant that nobody tried could count.
# It uses the variables tmp, hand, rerun_timeout and failed of the script that sources it.
# shellcheck disable=SC2154,SC2034 # those four are set and read there

# operators KIND: what gremlins puts in place of what, longest first.
operators() {
  case $1 in
    ARITHMETIC_BASE) echo '+:- *:/ /:* %:* -:+' ;;
    CONDITIONALS_BOUNDARY) echo '>=:> <=:< >:>= <:<=' ;;
    CONDITIONALS_NEGATION) echo '==:!= !=:== >=:< <=:> >:<= <:>=' ;;
    INCREMENT_DECREMENT) echo '++:-- --:++' ;;
    INVERT_ASSIGNMENTS) echo '+=:-= -=:+= *=:/= /=:*=' ;;
    INVERT_BITWISE) echo '&^:& <<:>> >>:<< &:| |:& ^:&' ;;
    INVERT_BWASSIGN) echo '&^=:&= <<=:>>= >>=:<<= &=:|= |=:&= ^=:&=' ;;
    INVERT_LOGICAL) echo '&&:|| ||:&&' ;;
    INVERT_LOOPCTRL) echo 'break:continue continue:break' ;;
    INVERT_NEGATIVES) echo '-:+' ;;
    REMOVE_SELF_ASSIGNMENTS) echo '&^=:= <<=:= >>=:= +=:= -=:= *=:= /=:= %=:= &=:= |=:= ^=:=' ;;
  esac
}

# mutate_line FILE LINE COLUMN KIND: change the operator that starts at that byte of the line.
mutate_line() {
  local pair
  for pair in $(set -f && operators "$4"); do
    if OLD=${pair%%:*} NEW=${pair#*:} LC_ALL=C awk -v line="$2" -v col="$3" '
      NR == line && substr($0, col, length(ENVIRON["OLD"])) == ENVIRON["OLD"] {
        $0 = substr($0, 1, col - 1) ENVIRON["NEW"] substr($0, col + length(ENVIRON["OLD"])); done = 1
      }
      { print }
      END { exit !done }
    ' "$1" >"$tmp/mutated"; then
      cp "$tmp/mutated" "$1"
      return
    fi
  done
  die "$1:$2:$3: no operator of kind $4 there"
}

# try_change NAME [built]: print what becomes of the change that is now in the tree. "built" is for a
# mutant that gremlins has already run the tests on: only the compiler is asked.
try_change() {
  if ! (cd "$tmp/tree" && go test -c -o "$tmp/test.bin" "./internal/$1") >"$tmp/rerun.log" 2>&1; then
    # A full disk fails here too, and must not pass for a mutant that nobody could have run.
    grep -qE '\.go:[0-9]+:[0-9]+:' "$tmp/rerun.log" || die "$1: cannot build: $(cat "$tmp/rerun.log")"
    echo 'not viable'
  elif [ "${2:-}" = built ]; then
    echo killed
  elif (cd "$tmp/tree" && go test -failfast -timeout "$rerun_timeout" "./internal/$1") >"$tmp/rerun.log" 2>&1; then
    echo lived
  elif grep -q 'panic: test timed out after' "$tmp/rerun.log"; then
    echo 'timed out'
  else
    echo killed
  fi
}

# rerun NAME FILE LINE COLUMN KIND [built]: try_change for one mutant of gremlins.
rerun() {
  local path=$tmp/tree/internal/$1/$2 result
  cp "$path" "$tmp/original"
  mutate_line "$path" "$3" "$4" "$5"
  result=$(try_change "$1" "${6:-}") || exit 1
  cp "$tmp/original" "$path"
  echo "$result"
}

# by_hand NAME: the changes of the package in scripts/mutants-by-hand.txt. Each has to compile and make
# a test fail. None can be allowed.
by_hand() {
  local name=$1 file old new path result
  while IFS=$'\t' read -r file old new; do
    [ "${file%/*}" = "internal/$name" ] || continue
    path=$tmp/tree/$file
    cp "$path" "$tmp/original"
    OLD=$old NEW=$new awk '
      { text = $0; sub(/^[ \t]+/, "", text) }
      text == ENVIRON["OLD"] { $0 = ENVIRON["NEW"]; found++ }
      { print }
      END { exit found != 1 }
    ' "$tmp/original" >"$path" || die "$file: want exactly one line to change by hand: $old"
    result=$(try_change "$name") || die "$name: could not try the change of $file"
    cp "$tmp/original" "$path"
    printf '%s\tBY_HAND\t%s\t0\t%s\t0\n' "$file" "$result" "$old" >>"$tmp/$name.results"
    [ "$result" = killed ] || {
      say "$name: a change by hand was not killed ($result): $file: \"$old\" to \"$new\""
      failed=1
    }
  done <"$hand"
}
