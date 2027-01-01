#!/usr/bin/env bash
# Judge the runs of all nine rows again, from a GitHub release. Usage: lab/evidence.sh
# docs/evidence/rows.sha256 lists the release: one line "SHA256  NAME.tar.gz" for each run, and in each
# file the one folder NAME/. EVIDENCE_URL is where the files are. The sums are those of git wherever
# they come from. The files are kept in .lab/evidence-release/. cmd/verdict then judges all runs and
# writes the table anew, which must be docs/TABLE.md.
#
# It exists so that the published table can be had again from the published runs. If it were wrong, a
# run that was changed, lost or swapped after the fact would still carry the table.
#
# "There and not on the list" is looked for in .lab/evidence-release/ only. The script does not ask
# GitHub what the release holds: a file there that is not on the list is never fetched, judged or seen.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C
url=${EVIDENCE_URL:-https://github.com/abd-ulbasit/etcd-minus-one/releases/download/rows}
list=docs/evidence/rows.sha256 table=docs/TABLE.md cache=.lab/evidence-release
fail() { echo "lab/evidence.sh: $*" >&2; exit 1; }

[ -f "$list" ] || fail "$list is missing: there is nothing to check the release against"
[ -s "$list" ] || fail "$list is empty"
[ -s "$table" ] || fail "$table is missing or empty: there is nothing to compare with"

mkdir -p "$cache"
tmp=$(mktemp -d .lab/evidence.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/runs"

# The whole list is read before anything is fetched.
line='^([0-9a-f]{64})  ([A-Za-z0-9][A-Za-z0-9._-]*)\.tar\.gz$'
names=() sums=() number=0
: >"$tmp/listed"
while IFS= read -r entry || [ -n "$entry" ]; do
  number=$((number + 1))
  [[ $entry =~ $line ]] || fail "line $number of $list is not \"SHA256  NAME.tar.gz\""
  sums+=("${BASH_REMATCH[1]}") names+=("${BASH_REMATCH[2]}")
  ! grep -qxF -- "${BASH_REMATCH[2]}.tar.gz" "$tmp/listed" || fail "$list names ${BASH_REMATCH[2]}.tar.gz twice"
  echo "${BASH_REMATCH[2]}.tar.gz" >>"$tmp/listed"
done <"$list"

shopt -s dotglob nullglob
for file in "$cache"/*; do
  [ "${file##*/}" = .DS_Store ] || grep -qxF -- "${file##*/}" "$tmp/listed" ||
    fail "$file is there and not on the list $list"
done

sum_is() { # FILE SUM WHAT
  local got
  if command -v sha256sum >/dev/null; then got=$(sha256sum "$1"); else got=$(shasum -a 256 "$1"); fi
  got=${got%% *}
  [ "$got" = "$2" ] || fail "$3 differs from the list: its sha256 is $got, $list says $2"
}

# unpack NAME: the folder NAME out of its file. A file of a release is not trusted to stay inside.
unpack() {
  local file=$cache/$1.tar.gz member
  tar -tzf "$file" >"$tmp/members" || fail "$1.tar.gz cannot be read as a packed folder"
  while IFS= read -r member; do
    case /$member/ in
      //*) fail "$1.tar.gz holds an absolute path: $member" ;;
      */../*) fail "$1.tar.gz holds a path with ..: $member" ;;
    esac
    case $member in
      "$1" | "$1"/*) ;;
      *) fail "$1.tar.gz holds $member, which is not in its folder $1" ;;
    esac
  done <"$tmp/members"
  # A link could lead a later file, or the judge, to anywhere. The long list marks each kind.
  tar -tvzf "$file" >"$tmp/kinds" || fail "$1.tar.gz cannot be read as a packed folder"
  ! grep -q '^[^d-]' "$tmp/kinds" || fail "$1.tar.gz holds something that is neither a file nor a folder"
  tar -xzf "$file" -C "$tmp/runs" || fail "$1.tar.gz cannot be unpacked"
}

# The index and not the values, so that bash 3.2 never expands an empty array.
for ((i = 0; i < ${#names[@]}; i++)); do
  file=${names[i]}.tar.gz
  if [ -e "$cache/$file" ]; then
    sum_is "$cache/$file" "${sums[i]}" "$cache/$file"
  else
    # The limits are for a server that answers and then sends nothing: without them this waits for ever.
    curl -fsSL --retry 3 --connect-timeout 20 --speed-limit 1024 --speed-time 30 -o "$tmp/$file" "$url/$file" || fail "cannot fetch $file from $url"
    sum_is "$tmp/$file" "${sums[i]}" "$file of the release"
    mv "$tmp/$file" "$cache/$file" # only a file with the right sum is kept
  fi
  unpack "${names[i]}"
done

# The alert rules are pinned in lab/fetch.sh.
chart=$(sed -n 's/^ *chart=//p' lab/fetch.sh)
[ -n "$chart" ] || fail 'lab/fetch.sh names no chart'
lab/fetch.sh rules
# -trimpath lets every clone use the same build cache.
go build -trimpath -o "$tmp/verdict" ./cmd/verdict || fail 'cmd/verdict does not build'
# It wants nine runs for each of the nine rows, and says which row has another number.
"$tmp/verdict" table -rules ".lab/$chart" -o "$tmp/TABLE.md" "$tmp/runs"/* || fail 'the runs cannot be judged'

# row FILE N: the line of row N in the summary, and its section.
row() {
  awk -v n="$2" '/^## / { on = index($0, "## Row " n ":") == 1 }
    on || index($0, "| " n " |") == 1 || index($0, "| " n " (") == 1' "$1"
}
# No difference is printed: it would put answers into the log of a public job.
for n in 1 2 3 4 5 6 7 8 9; do
  now=$(row "$tmp/TABLE.md" "$n")
  if [ "$(row "$table" "$n")" = "$now" ]; then
    echo "row $n: judged again, same"
  else
    echo "row $n: judged again, not the same"
  fi
done
cmp -s "$table" "$tmp/TABLE.md" && exit 0
cp "$tmp/TABLE.md" .lab/evidence-TABLE.md
fail "$table is not what the judge writes from these runs: the new one is in .lab/evidence-TABLE.md"
