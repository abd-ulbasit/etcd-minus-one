#!/usr/bin/env bash
# The search for what may not be published: a home path, an email address, a token or a key, and for a
# file of a run in a cluster also a key in base64 and an address outside the cluster. lab/collect.sh
# searches every file of a run with it, and scripts/cluster-job.sh the log of a step that failed before
# it is uploaded. Source it after "fail" is defined.
#
# It exists so that there is one search and not two. If it were wrong, a home folder or a key would be
# published.
#
# Not looked for is what the head of lab/collect.sh lists.

# The patterns are read from scripts/check-text.sh, so that there is one list and not two. Its first
# one, the em dash, is about our own words and not about what a run may give away.
patterns=() names=()
eval "$(sed -n '/^emdash=/,/^names=/p' "$(dirname "${BASH_SOURCE[0]}")/../scripts/check-text.sh")"
if [ "${#patterns[@]}" -ne 4 ] || [ "${#names[@]}" -ne 4 ] || [ "${names[0]}" != "em dash" ]; then
  fail "scripts/check-text.sh no longer has its patterns where they are read from"
fi

# field FILE NAME PATTERN: the text of a field of want.json that looks like this.
field() { sed -n "s/.*\"$2\"[[:space:]]*:[[:space:]]*\"\($3\)\".*/\1/p" "$1"; }

# search_as_cluster NET: from now on, search a file as one of a run in a cluster whose own network is
# NET. It returns 1, and changes nothing, when NET is not a private network of at least /16: with
# "0.0.0.0/0" every address would pass.
cluster=""
private_net='^(10(\.[0-9]{1,3}){3}|172\.(1[6-9]|2[0-9]|3[01])(\.[0-9]{1,3}){2}|192\.168(\.[0-9]{1,3}){2})/(1[6-9]|2[0-9]|3[0-2])$'
search_as_cluster() {
  [[ $1 =~ $private_net ]] || return 1
  net=$1 cluster=1
  # A certificate or a key inside a kubeconfig or a Secret is base64, which no pattern above sees.
  # "-----BEGIN " can start at three places in a group of base64, and each reads differently.
  patterns+=('LS0tLS1CRUdJT|0tLS0tQkVHSU4g|tLS0tLUJFR0lO')
  names+=("base64 of a PEM block")
}

# decode FILE: its lines with %XX, \uXXXX, \n, \r, \t and \/ turned into what they stand for, or a
# space. No line is added or lost, so the line numbers hold.
decode() {
  LC_ALL=C awk '
    function hex(text,   i, v) {
      for (i = 1; i <= length(text); i++) v = v * 16 + index("0123456789abcdef", tolower(substr(text, i, 1))) - 1
      return v
    }
    {
      out = ""; rest = $0
      while (match(rest, /%[0-9A-Fa-f][0-9A-Fa-f]|\\+(u[0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f]|[nrt\/])/)) {
        found = substr(rest, RSTART, RLENGTH)
        code = 32
        if (found ~ /^%/) code = hex(substr(found, 2))
        else if (found ~ /\/$/) code = 47
        else if (length(found) > 5) code = hex(substr(found, length(found) - 3))
        out = out substr(rest, 1, RSTART - 1) (code > 32 && code < 127 ? sprintf("%c", code) : " ")
        rest = substr(rest, RSTART + RLENGTH)
      }
      print out rest
    }' "$1"
}

# addresses FILE: the first lines with an address that may not go out. Allowed are 127.0.0.0/8, the
# service and Pod networks of kind (10.96.0.0/16, 10.244.0.0/16), the network that want.json names,
# fc00::/7 (private by its definition; not fe80::/10, which can hold the address of a network card),
# and what is nobody's: 0.0.0.0, :: and ::1. Dotted numbers of five parts are read as address.port.
addresses() { # FILE [UNDONE], the second when undoing the escapes changed the file
  local view status found
  # IPv4 in both: "100%45.67.89.10" holds an address only as it is, "%22203.0.113.7" only undone.
  for view in "$1" ${2:+"$2"}; do
    status=0
    found=$(LC_ALL=C grep -naoE -- '[0-9]+(\.[0-9]+){3,}' "$view") || status=$?
    [ "$status" -le 1 ] || return 1
    [ -n "$found" ] || continue
    LC_ALL=C awk -v net="$net" '
      function number(text,   p, i, v) {
        split(text, p, ".")
        for (i = 1; i <= 4; i++) { if (p[i] == "" || length(p[i]) > 3 || p[i] + 0 > 255) return -1; v = v * 256 + p[i] }
        return v
      }
      {
        colon = index($0, ":"); line = substr($0, 1, colon - 1); a = substr($0, colon + 1)
        if (split(a, p, ".") > 5 || (v = number(a)) < 0) next
        two = int(v / 65536)
        if (v == 0 || int(v / 16777216) == 127 || two == 10 * 256 + 96 || two == 10 * 256 + 244) next
        split(net, q, "/")
        if (int(v / 2 ^ (32 - q[2])) == int(number(q[1]) / 2 ^ (32 - q[2]))) next
        print line
      }
      ' <<<"$found" || return 1
  done
  # IPv6 in both too: undone, "2001:db8::beef%73" ends in "beefs" and is no address any more. Only
  # the lines that can hold one are picked: "grep -o" on every line is slow.
  for view in "$1" ${2:+"$2"}; do
    status=0
    found=$(LC_ALL=C grep -naE -- '::|:([0-9A-Fa-f]{1,4}:){5}' "$view") || status=$?
    [ "$status" -le 1 ] || return 1
    [ -n "$found" ] || continue
    LC_ALL=C awk '
      {
        colon = index($0, ":"); line = substr($0, 1, colon - 1)
        text = substr($0, colon + 1)
        # An escape ends what stands before it, so that "\u003e::1" is not read as "003e::1".
        gsub(/%[0-9A-Fa-f][0-9A-Fa-f]|\\+(u[0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f]|[nrt\/])/, " ", text)
        n = split(text, token, /[^0-9A-Za-z_:]+/)
        for (i = 1; i <= n; i++) {
          a = token[i]
          if (index(a, ":") == 0) continue
          # Letters glued behind the last group, as in "2001:db8::1is", are not part of it.
          if (a ~ /:[0-9A-Fa-f]*[0-9][0-9A-Fa-f]*[g-zG-Z_][0-9A-Za-z_]*$/) sub(/[g-zG-Z_][0-9A-Za-z_]*$/, "", a)
          # Words before it, as in "addr:". Of a group with letters glued before it, "isfe80", the group stays.
          while (match(a, /^[0-9A-Za-z_]*[g-zG-Z_][0-9A-Za-z_]*:/)) {
            group = substr(a, 1, RLENGTH - 1)
            sub(/^.*[g-zG-Z_]/, "", group)
            if (length(group) >= 3 && group ~ /[0-9]/) { a = group substr(a, RLENGTH); break }
            a = substr(a, RLENGTH + 1)
          }
          if (a ~ /[^0-9A-Fa-f:]/) continue # a word such as Cache::Add
          if (a ~ /[^:]:$/) sub(/:$/, "", a)
          if (a ~ /^:[^:]/) sub(/^:/, "", a)
          groups = split(a, p, ":") # 8 are an address, 9 an address and a port
          if (a !~ /::/ && (groups < 8 || groups > 9)) continue
          if (a == "::" || a == "::1" || a ~ /^[Ff][CcDd][0-9A-Fa-f][0-9A-Fa-f]:/) continue
          if (a ~ /^::ffff:[0-9][0-9]?[0-9]?$/) continue # the IPv4 address that follows is looked at
          print line
          break
        }
      }' <<<"$found" || return 1
  done
}

# search FILE NAME: one line "NAME:LINES: KIND" for each kind that was found. It returns 0 when nothing
# was found, 1 when something was, and 2 when the file cannot be looked into, with the reason as a line.
search() (
  file=$1 name=$2 refused=0 again="" # the decoded copy, when it differs from the file
  if [ -n "$cluster" ]; then
    decoded=$(mktemp) || return 2
    trap 'rm -f "$decoded"' EXIT
    # UTF-16 and zipped data have NUL bytes, and the searches below would find nothing in them.
    [ "$(LC_ALL=C tr -d '\000' <"$file" | wc -c)" -eq "$(wc -c <"$file")" ] ||
      { echo "$name has a NUL byte, so it cannot be looked into"; return 2; }
    decode "$file" >"$decoded" || { echo "cannot undo the escapes in $name"; return 2; }
    cmp -s "$file" "$decoded" || again=$decoded
  fi
  for ((i = 1; i < ${#patterns[@]}; i++)); do
    # -a: a file that looks binary is searched too. grep: 0 found, 1 not found, else it failed.
    grepped=0
    found=$(LC_ALL=C grep -naE -- "${patterns[i]}" "$file") || grepped=$?
    if [ "$grepped" -eq 1 ] && [ -n "$again" ]; then
      grepped=0
      found=$(LC_ALL=C grep -naE -- "${patterns[i]}" "$again") || grepped=$?
    fi
    [ "$grepped" -le 1 ] || { echo "grep failed on $name"; return 2; }
    [ "$grepped" -eq 0 ] || continue
    # The line numbers only: printing what was found would put it into one more log.
    echo "$name:$(cut -d: -f1 <<<"$found" | head -n 5 | paste -sd, -): ${names[i]}"
    refused=1
  done
  [ -n "$cluster" ] || return "$refused"
  found=$(addresses "$file" "$again") || { echo "cannot look for addresses in $name"; return 2; }
  if [ -n "$found" ]; then
    echo "$name:$(sort -un <<<"$found" | awk 'NR <= 5' | paste -sd, -): address"
    refused=1
  fi
  return "$refused"
)
