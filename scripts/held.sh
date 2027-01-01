#!/usr/bin/env bash
# held.sh FOLDER...: for every twin among these run folders, how long minus held what it held, in run A
# and in run B. A line of a message ends at t_out, the end of a stream at t.
#
# It exists so that the logs of the workflows show how near the twins come to the 3 seconds that
# "verdict" allows when many runs share one machine. It decides nothing: a twin that was held too long
# is refused there. If it were wrong, a machine that is too full would look as if it had room.
set -euo pipefail

[ $# -gt 0 ] || { echo "usage: scripts/held.sh FOLDER..." >&2 && exit 2; }
twins=0
for dir in "$@"; do
  want=$(cat "$dir/want.json")
  [[ $want == *'"variant": "twin"'* ]] || continue
  twins=$((twins + 1))
  row=$(sed -n 's/^{"row": \([1-9]\),.*/\1/p' <<<"$want")
  for part in a b; do
    gzip -dc "$dir/$part/minus.jsonl.gz" | awk -v what="row $row twin, run $part" '
      function number(name) {
        if (!match($0, "\"" name "\":[0-9]+")) return 0
        return substr($0, RSTART + length(name) + 3, RLENGTH - length(name) - 3) + 0
      }
      /"did":"held"/ {
        end = index($0, "\"kind\":\"close\"") ? number("t") : number("t_out")
        if (end == 0) { unsent++; next }
        s = (end - number("t_in")) / 1000000
        if (!n || s < low) low = s
        if (!n || s > high) high = s
        n++
      }
      END {
        line = n ? sprintf("%d held, from %.3f to %.3f s", n, low, high) : "nothing held"
        if (unsent) line = line sprintf(", %d never sent", unsent)
        print what ": " line
      }'
  done
done
[ "$twins" -gt 0 ] || { echo "held.sh: there is no twin among these folders" >&2 && exit 1; }
