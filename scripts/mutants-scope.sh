# shellcheck shell=bash
# Which packages scripts/mutants.sh tries: the parts of the CI job, the packages that are not mutated
# and why, and what a change can reach. If this were wrong, a package of the judge could go without a
# mutant and every check would still be green.
# It uses root, say, die and mutate of the script that sources it.
# shellcheck disable=SC2154,SC2034 # set there and read there

# Each line is one part of the CI job. They are spread by their time in CI, to stay well under the
# limit of 40 minutes for each, which is there to end a job that hangs. The slowest, agree:negation, took
# 14 and then 15 on two machines of GitHub. agree, cluster, clusterrun, fired, questions and table are in
# two or three shares in as many parts: cluster in one piece took its part 27 to 36 minutes, clusterrun
# with the alerts of its run up to 37, and the job has 40.
# "takes" in scripts/mutants.sh says what each share is.
parts=(
  "agree:swaps"
  "agree:negation"
  "questions:rest noticed cluster:negation"
  "record storejudge runfolder follow rows kinds"
  "fired:rest"
  "fired:negation"
  "questions:negation breaks fits"
  "agree:others runshape"
  "table:negation situation clusterverdict"
  "table:rest cluster:rest"
  "clusterrun:negation"
  "clusterrun:rest"
)
read -ra packages <<<"${parts[*]}"

# Every other folder under internal/, as "name: why". A new package fails every run until somebody
# puts it in a part or here.
unmutated=(
  "fakeetcd: a stand-in for etcd that only tests import"
  "minus: the proxy. It judges no run: package fired judges what it logged"
  "observe: the client of run B. It records answers and judges none"
  "replay: it holds tests only"
  "shape: it names requests for contract/requests.txt and judges no run"
)

module() { (cd "$root" && go list -m) || die "go list failed: cannot name the module"; }

# check_scope: the lists and the folders under internal/ must match, one for one.
check_scope() {
  local found prefix name entry unit shares bad=0
  local -a mutated=() shared=() listed=()
  prefix=$(module)/internal/
  found=$(cd "$root" && go list -f '{{.ImportPath}}' ./internal/...) || die "go list failed: cannot name the packages"
  for unit in "${packages[@]}"; do
    [ "$(grep -cxF "$unit" <(printf '%s\n' "${packages[@]}"))" -eq 1 ] || { say "$unit: in the parts twice" && bad=1; }
    case $unit in
      *:*) shared+=("${unit%:*}") ;;
      *) mutated+=("$unit") ;;
    esac
  done
  # Here mutated holds only the packages that are not in shares.
  local whole=" ${mutated[*]} "
  for name in $(printf '%s\n' "${shared[@]}" | LC_ALL=C sort -u); do
    shares=$(printf '%s\n' "${packages[@]}" | sed -n "s/^$name://p" | LC_ALL=C sort | tr '\n' ' ')
    # These two sets have every kind of mutant once.
    case $shares in
      'negation rest ' | 'negation others swaps ') ;;
      *) say "$name: its shares do not make a whole: ${shares% }" && bad=1 ;;
    esac
    [[ $whole != *" $name "* ]] || { say "$name: whole and in shares" && bad=1; }
    mutated+=("$name")
  done
  for entry in "${unmutated[@]}"; do
    name=${entry%%:*}
    [[ $entry == *': '?* ]] || { say "$name: no reason why it is not mutated" && bad=1; }
    [[ " ${mutated[*]} " != *" $name "* ]] ||
      { say "$name: mutated and in the list of packages that are not" && bad=1; }
    listed+=("$name")
  done
  listed+=("${mutated[@]}")
  for name in $found; do
    name=${name#"$prefix"}
    # changed() knows a file by the first folder under internal/ only.
    [[ $name != */* ]] || { say "$name: deeper than internal/NAME, so a change to it is not followed" && bad=1; }
    [[ " ${listed[*]} " == *" $name "* ]] ||
      { say "$name: in no part and not in the list of packages that are not mutated" && bad=1; }
  done
  for name in "${listed[@]}"; do
    grep -qxF "$prefix$name" <<<"$found" || { say "$name: listed, but there is no such package" && bad=1; }
  done
  [ "$bad" -eq 0 ] || die "the lists in scripts/mutants-scope.sh do not match internal/"
}

# changed BASE HEAD: the folders under internal/ with a changed file, or "all". Anything that no line
# here knows is "all": a rule that says too little would skip a package without a sound.
changed() {
  local files path names=''
  # --no-renames: a moved file counts where it was and where it is.
  files=$(git -C "$root" diff --name-only --no-renames "$1...$2") || die "git cannot compare $1 with $2"
  [ -n "$files" ] || files=nothing-changed
  while IFS= read -r path; do
    case $path in
      # These change how every package is tried.
      scripts/mutants* | go.mod | go.sum | Makefile | .github/workflows/check.yml) names=all && break ;;
      internal/*/*) path=${path#internal/} && names="$names ${path%%/*}" ;;
      internal/*) names=all && break ;;
      docs/* | specs/* | cmd/* | lab/* | contract/* | scripts/* | .github/*) ;;
      */*) names=all && break ;;
      *.md | LICENSE | .gitignore) ;;
      *) names=all && break ;;
    esac
  done <<<"$files"
  echo "$names"
}

# reached NAMES: those packages and every package under internal/ that imports one of them, directly or
# not, in its code or in its tests.
reached() {
  local graph prefix
  prefix=$(module)/internal/
  graph=$(cd "$root" && go list -f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' \
    ./internal/...) || die "go list failed: cannot tell who imports what"
  awk -v prefix="$prefix" -v names="$1" '
    BEGIN { split(names, list, " "); for (i in list) hit[prefix list[i]] = 1 }
    { line[NR] = $0 }
    END {
      do {
        more = 0
        for (i = 1; i <= NR; i++) {
          n = split(line[i], word, " ")
          for (f = 2; f <= n; f++)
            if (!(word[1] in hit) && word[f] in hit) { hit[word[1]] = 1; more = 1 }
        }
      } while (more)
      for (p in hit) print substr(p, length(prefix) + 1)
    }
  ' <<<"$graph"
}

# affected_units BASE HEAD UNIT...: those of the units whose package the change can reach, one to a line.
affected_units() {
  local names found unit
  names=$(changed "$1" "$2") || exit 1
  shift 2
  if [ "$names" != all ]; then
    found=$(reached "$names") || exit 1
  fi
  for unit in "$@"; do
    [ "$names" != all ] && ! grep -qxF "${unit%:*}" <<<"$found" || echo "$unit"
  done
}

# affected WHAT BASE HEAD UNIT...: try those of the units that the change reaches. When there is none,
# say so in words that nobody takes for a part that ran and passed.
affected() {
  local what=$1 base=$2 head=$3 units unit
  local -a chosen=()
  shift 3
  units=$(affected_units "$base" "$head" "$@") || exit 1
  for unit in $units; do chosen+=("$unit"); done
  if [ ${#chosen[@]} -eq 0 ]; then
    local none="NOTHING WAS TRIED: no package$what is reached by the change from $base to $head"
    echo "mutants.sh: $none"
    [ -z "${GITHUB_ACTIONS:-}" ] || echo "::notice title=mutants::$none"
    return
  fi
  echo "mutants.sh: the change from $base to $head reaches: ${chosen[*]}"
  mutate "${chosen[@]}"
}
