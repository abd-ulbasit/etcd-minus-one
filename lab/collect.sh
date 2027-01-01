#!/usr/bin/env bash
# Make the folder of a run that may be kept and published. Usage: lab/collect.sh FROM TO
# FROM holds the plain files of a whole run. TO gets them with those under a/ and b/ gzipped. A
# file with a home path, an email address or a token or key in it is refused, and so are a missing
# file and anything that is neither a file nor a folder. Then there is no TO at all.
#
# The folder of a run in a cluster, whose want.json says "cluster": true, is held to more: it has the
# files of such a run and nothing else, each log of the API server starts with "run ID", every file is
# text without a NUL byte, and none has an address outside the cluster, whose own network want.json
# names. Its files are searched as they are and again with the escapes of JSON and URLs undone, once.
#
# Not looked for in them:
#   - A key without a mark: a whole kubeconfig in base64 (the marks inside are then encoded twice), a
#     key in DER, a token without a known start. The audit policy of the cluster records no Secrets.
#   - An IPv4 address written with dashes, or among six or more numbers with dots, or as the last four
#     of five: real logs write dates, IDs, versions and OIDs that way.
#   - 2001:db8::beefis, 2001:db8::1:http, \x20 and an escape of an escape: these programs write none.
#
# What is not looked for: the logs of the API server name it "apiserver-HASH", a hash of the host
# name without salt. Who guesses the host name can confirm it. Publish runs from GitHub's machines,
# not from your own.
#
# It exists because the logs of a run are written by other programs, on somebody's own machine, and
# are meant to be published. If it were wrong, a home folder or a key would go out with them, or
# half a run would look like a whole one.
set -euo pipefail

fail() { echo "lab/collect.sh: $1" >&2; exit 1; }
[ $# -eq 2 ] || { echo "usage: lab/collect.sh FROM TO" >&2; exit 2; }
from=${1%/} to=$2

# The patterns are read from scripts/check-text.sh, so that there is one list and not two. Its first
# one, the em dash, is about our own words and not about what a run may give away.
patterns=() names=()
eval "$(sed -n '/^emdash=/,/^names=/p' "$(dirname "$0")/../scripts/check-text.sh")"
if [ "${#patterns[@]}" -ne 4 ] || [ "${#names[@]}" -ne 4 ] || [ "${names[0]}" != "em dash" ]; then
  fail "scripts/check-text.sh no longer has its patterns where they are read from"
fi

[ -d "$from" ] || fail "$from is not a folder"
# field NAME PATTERN: the text of a field of want.json that looks like this.
field() { sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"\($2\)\".*/\1/p" "$from/want.json"; }
[ -f "$from/want.json" ] || fail "want.json is missing: this is not a whole run"
cluster=""
if grep -q '"cluster"' "$from/want.json"; then
  grep -Eq '"cluster"[[:space:]]*:[[:space:]]*true' "$from/want.json" ||
    fail 'want.json: "cluster" is there and is not true'
  cluster=1
fi

files=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/metrics.jsonl b/apiserver-1.log b/apiserver-2.log)
if [ -n "$cluster" ]; then
  files+=(b/cluster.jsonl b/audit.jsonl b/alerts.jsonl)
else
  files+=(b/observation.jsonl)
  # Without this a run in a cluster whose want.json does not say so would get the fewer checks.
  for name in b/cluster.jsonl b/audit.jsonl b/alerts.jsonl; do
    [ ! -e "$from/$name" ] || fail "$name is a file of a cluster run, and want.json does not say \"cluster\": true"
  done
fi
for name in "${files[@]}"; do
  [ -f "$from/$name" ] || fail "$name is missing: this is not a whole run"
done

# A link would be copied as it is, with a path that was never looked at.
other=$(find "$from" ! -type f ! -type d)
[ -z "$other" ] || fail "$(head -n 1 <<<"${other//"$from"\//}") is neither a file nor a folder"

if [ -n "$cluster" ]; then
  # Everything that may be there, so that a kubeconfig or the log of the kubelet cannot slip in.
  allowed='^(want\.json|a|a/minus\.jsonl|a/saved|a/saved/(result\.json|requests\.jsonl)|a/saved/clients'
  allowed+='|a/saved/clients/client-[0-9]+(/(operations|watch)\.json)?'
  allowed+='|b|b/(minus|cluster|audit|metrics|alerts)\.jsonl|b/apiserver-[12]\.log)$'
  while IFS= read -r -d '' entry; do
    [[ ${entry#"$from"/} =~ $allowed ]] || fail "${entry#"$from"/} is not a file of a cluster run"
  done < <(find "$from" -mindepth 1 -print0)

  run=$(field run '[A-Za-z0-9._-]*')
  [[ $run =~ ^[A-Za-z0-9._-]+$ ]] || fail "want.json has no run ID"
  for name in b/apiserver-1.log b/apiserver-2.log; do
    [ "$(head -n 1 "$from/$name")" = "run $run" ] || fail "$name: the first line is not \"run ID\" of want.json"
  done

  # A private network of at least /16: with "0.0.0.0/0" every address would pass.
  net=$(field network '[0-9./]*')
  private='^(10(\.[0-9]{1,3}){3}|172\.(1[6-9]|2[0-9]|3[01])(\.[0-9]{1,3}){2}|192\.168(\.[0-9]{1,3}){2})/(1[6-9]|2[0-9]|3[0-2])$'
  [[ $net =~ $private ]] || fail "want.json names no private network of at least /16"
  # A certificate or a key inside a kubeconfig or a Secret is base64, which no pattern above sees.
  # "-----BEGIN " can start at three places in a group of base64, and each reads differently.
  patterns+=('LS0tLS1CRUdJT|0tLS0tQkVHSU4g|tLS0tLUJFR0lO')
  names+=("base64 of a PEM block")
  decoded=$(mktemp)
  trap 'rm -f "$decoded"' EXIT
fi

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

refused=0 again="" # the decoded copy, when it differs from the file
while IFS= read -r -d '' file; do
  name=${file#"$from"/}
  [[ $name != *.gz ]] || fail "$name is zipped, so it cannot be looked into"
  if [ -n "$cluster" ]; then
    # UTF-16 and zipped data have NUL bytes, and the searches below would find nothing in them.
    [ "$(LC_ALL=C tr -d '\000' <"$file" | wc -c)" -eq "$(wc -c <"$file")" ] ||
      fail "$name has a NUL byte, so it cannot be looked into"
    decode "$file" >"$decoded" || fail "cannot undo the escapes in $name"
    again=""
    cmp -s "$file" "$decoded" || again=$decoded
  fi
  for ((i = 1; i < ${#patterns[@]}; i++)); do
    # -a: a file that looks binary is searched too. grep: 0 found, 1 not found, else it failed.
    status=0
    found=$(LC_ALL=C grep -naE -- "${patterns[i]}" "$file") || status=$?
    if [ "$status" -eq 1 ] && [ -n "$again" ]; then
      status=0
      found=$(LC_ALL=C grep -naE -- "${patterns[i]}" "$again") || status=$?
    fi
    [ "$status" -le 1 ] || fail "grep failed on $name"
    [ "$status" -eq 0 ] || continue
    # The line numbers only: printing what was found would put it into one more log.
    echo "lab/collect.sh: refused $name:$(cut -d: -f1 <<<"$found" | head -n 5 | paste -sd, -): ${names[i]}" >&2
    refused=1
  done
  [ -n "$cluster" ] || continue
  found=$(addresses "$file" "$again") || fail "cannot look for addresses in $name"
  if [ -n "$found" ]; then
    echo "lab/collect.sh: refused $name:$(sort -un <<<"$found" | awk 'NR <= 5' | paste -sd, -): address" >&2
    refused=1
  fi
done < <(find "$from" -type f -print0)
[ "$refused" -eq 0 ] || exit 1

# Built under another name and moved into place last: what is there under TO is whole.
{ [ ! -e "$to" ] && [ ! -e "$to.partial" ]; } || fail "$to is already there, whole or partial"
mkdir -p "$(dirname "$to")"
cp -R "$from" "$to.partial"
find "$to.partial/a" "$to.partial/b" -type f -exec gzip -n {} +
mv "$to.partial" "$to"
