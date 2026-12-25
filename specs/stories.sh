#!/usr/bin/env bash
# Save some of the model's stories as files, so that a Go test can play them against the real minus.
# If these files were wrong or stale, the replay could pass while the code and the model disagree.
# Usage: specs/stories.sh          make them again and compare with specs/stories/
#        specs/stories.sh write    replace specs/stories/
#        specs/stories.sh seeds MODULE N
#                                  try the seeds 1 to N of drop or overtake, say which are refused
#                                  and why, and count them. Saves nothing. Stops if a tool fails.
# Needs: Node 22 or newer. No Java and no download: quint's "typescript" backend needs neither.
set -euo pipefail
cd "$(dirname "$0")"

# A seed picks one story, the same one every time. These were picked to differ from each other and,
# for drop and overtake, to be stories our flag can play (see "tidy" below). If the model changes,
# pick again, with "seeds".
DROP_SEEDS=(1 7 8 11 27 30)
INTACT_SEEDS=(1 3 12)
# The first three seeds that are accepted, then the first whose progress overtakes twice (30), and
# the first two where it passes a second change behind the held one (49 and 60).
OVERTAKE_SEEDS=(1 2 5 30 49 60)

mode=${1:-compare}
case $mode in
compare | write) ;;
seeds)
  [[ $# -eq 3 && ($2 == drop || $2 == overtake) ]] || { echo "usage: specs/stories.sh seeds drop|overtake N" >&2; exit 2; } ;;
*) echo "usage: specs/stories.sh [write | seeds MODULE N]" >&2; exit 2 ;;
esac
[ node_modules/.package-lock.json -nt package-lock.json ] || npm ci --silent
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir "$out/new"

# tidy RAW MODULE SEED: quint's trace as plain JSON, one state per line, without the date.
# It refuses a "drop" story that our flag cannot play: minus hides one change from every watch for
# as long as it runs. So the story must drop one change and never send it. Dropping that same change
# again after a reconnect is what the flag does, so that is allowed.
tidy() {
  node - "$@" <<'JS'
const [file, main, seed] = process.argv.slice(2);
const plain = (v) => {
  if (Array.isArray(v)) return v.map(plain);
  if (v === null || typeof v !== 'object') return v;
  if ('#bigint' in v) return Number(v['#bigint']);
  if ('#set' in v) return v['#set'].map(plain);
  if ('#map' in v) return Object.fromEntries(v['#map'].map(([k, x]) => [k, plain(x)]));
  const odd = Object.keys(v).find((k) => k.startsWith('#'));
  if (odd) throw new Error(`${main} seed ${seed}: cannot read ${odd} in quint's trace`);
  return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, plain(x)]));
};
const states = JSON.parse(require('fs').readFileSync(file, 'utf8')).states.map((raw) => {
  const { '#meta': _, 'mbt::actionTaken': action, 'mbt::nondetPicks': picks, ...vars } = raw;
  const state = { action };
  // Only the arguments the action takes: quint also lists "r" for actions that have no use for it.
  for (const [name, p] of Object.entries(picks)) {
    if (p.tag === 'Some' && (name !== 'r' || action === 'openWatch')) state[name] = plain(p.value);
  }
  for (const [name, v] of Object.entries(vars)) state[name.split('::').pop()] = plain(v);
  return state;
});
// drop(): why our flag cannot play this "drop" story, or nothing if it can.
const drop = () => {
  // Which change each such step dealt with, as key@revision.
  const dealt = (action) => states.filter((s) => s.action === action).map((s) => `${s.k}@${s.sent[s.k]}`);
  const dropped = [...new Set(dealt('dropChange'))];
  if (dropped.length !== 1) return `drops ${dropped.length} different changes, must drop exactly one`;
  if (dealt('sendChange').includes(dropped[0])) return `sends the dropped change ${dropped[0]}`;
};

// overtake(): the same for an "overtake" story. The model puts a progress message ahead of everything
// on the way. A "moment" is one that goes ahead of a change. The held change is the first one
// overtaken at the first moment. A story can fail several rules: the lowest number is named.
const overtake = () => {
  const failed = [];
  const fail = (rule, why) => failed.push([rule, why]);
  let held, sentSince = false;
  for (let i = 1; i < states.length; i++) {
    if (states[i].action === 'sendChange') sentSince = true;
    if (states[i].action !== 'sendProgress') continue;
    const way = states[i - 1].stream;
    if (way.some((m) => m.tag === 'Created')) fail(2, 'progress overtakes the message that a watch is ready');
    const first = way.find((m) => m.tag === 'Change')?.value;
    if (!first) continue;
    if (held && sentSince) fail(5, 'progress overtakes at two moments with a sent change between them');
    held ??= first;
    sentSince = false;
    if (first.key !== held.key || first.revision !== held.revision) {
      fail(3, 'the changes it overtakes do not begin with the held one');
    }
  }
  if (!held) fail(1, 'progress never overtakes a change');
  else if (held.revision !== states.at(-1).log.indexOf(held.key) + 1) {
    fail(4, "the held change is not the key's first write");
  }
  return failed.sort((a, b) => a[0] - b[0])[0]?.[1];
};

const why = { drop, overtake }[main]?.();
// 3 says "this seed is refused". Any other failure is of a tool, and node's own is 1.
if (why) {
  console.error(`${main} seed ${seed}: ${why}`);
  process.exit(3);
}
const lines = states.map((s) => JSON.stringify(s)).join(',\n');
console.log(`{"main":"${main}","seed":${Number(seed)},"states":[\n${lines}\n]}`);
JS
}

# make_story MODULE INVARIANT SEED [SAMPLES]: prints a story in which the model checker breaks INVARIANT.
# Returns 3 if the seed gives no story we can use.
make_story() {
  rm -f "$out/raw.json"
  npx --no-install quint run watch.qnt --main="$1" --invariant="$2" --mbt --backend=typescript \
    --seed="$3" --max-samples="${4:-20000}" --out-itf="$out/raw.json" >"$out/log" 2>&1 || true
  # Without a violation the story does not reach the case it is saved for.
  if ! grep -q '\[violation\]' "$out/log"; then
    cat "$out/log" >&2
    grep -q '\[ok\]' "$out/log" || { echo "$1 seed $3: quint failed" >&2; exit 1; }
    echo "$1 seed $3: $2 was not broken" >&2
    exit 3
  fi
  tidy "$out/raw.json" "$1" "$3"
}

if [ "$mode" = seeds ]; then
  for ((seed = 1; seed <= $3; seed++)); do
    status=0
    (make_story "$2" copyIsTrue "$seed") >/dev/null 2>"$out/why" || status=$?
    case $status in
    0) echo "$2 seed $seed: accepted" ;;
    3) tail -1 "$out/why" ;;
    *) cat "$out/why" >&2; exit 1 ;;
    esac
  done | tee "$out/seeds"
  sed 's/^.* seed [0-9]*: //' "$out/seeds" | sort | uniq -c
  exit 0
fi

# refused REASON MODULE INVARIANT SEED [SAMPLES]: make_story must refuse this one, for that reason. The
# saved seeds never reach a refusal, so without this one could be lost unnoticed.
refused() {
  # In a subshell: make_story exits when it refuses, and that must not end the script without a word.
  if (make_story "${@:2}") >/dev/null 2>"$out/why" || ! grep -qF "$1" "$out/why"; then
    cat "$out/why" >&2
    echo "$2 seed $4 was not refused with \"$1\". If the model changed: pick another bad seed" >&2
    exit 1
  fi
}
refused "sends the dropped change" drop copyIsTrue 4
refused "must drop exactly one" drop copyIsTrue 20
# Where copyIsTrue has given no story for a rule, the model's interesting case does.
refused "progress never overtakes a change" overtake neverAllHappened 1
refused "the message that a watch is ready" overtake copyIsTrue 3
refused "do not begin with the held one" overtake copyIsTrue 74
refused "not the key's first write" overtake copyIsTrue 11
refused "at two moments with a sent change between them" overtake copyIsTrue 79
# intact cannot break the promise, so a few samples are enough to get no violation.
refused "copyIsTrue was not broken" intact copyIsTrue 1 100

# seeds goes on past a refused seed and counts: of the seeds 1 to 3, the third is refused.
if ! ./stories.sh seeds overtake 3 >"$out/three" 2>&1 || ! grep -qx ' *2 accepted' "$out/three" ||
  ! grep -qx ' *1 progress overtakes the message that a watch is ready' "$out/three"; then
  cat "$out/three" >&2
  echo "seeds did not count two accepted and one refused. If the model changed: check them by hand" >&2
  exit 1
fi

# It counts refusals, and only those: a wrong module name or a tool that failed must stop it.
mkdir "$out/broken"
printf '#!/bin/sh\nexit 1\n' >"$out/broken/npx"
chmod +x "$out/broken/npx"
if ./stories.sh seeds intact 1 >/dev/null 2>&1; then echo "seeds took the module intact" >&2; exit 1; fi
if PATH="$out/broken:$PATH" ./stories.sh seeds overtake 1 >"$out/why" 2>&1 ||
  ! grep -qF "quint failed" "$out/why"; then
  cat "$out/why" >&2
  echo "seeds did not stop at a failed quint and say so" >&2
  exit 1
fi

# For drop and overtake the promise itself fails. For intact it cannot, so ask for the model's interesting case.
for seed in "${DROP_SEEDS[@]}"; do make_story drop copyIsTrue "$seed" >"$out/new/drop-$seed.json"; done
for seed in "${OVERTAKE_SEEDS[@]}"; do make_story overtake copyIsTrue "$seed" >"$out/new/overtake-$seed.json"; done
for seed in "${INTACT_SEEDS[@]}"; do make_story intact neverAllHappened "$seed" >"$out/new/intact-$seed.json"; done

# A minus that hides the change from the first watch only would let it through after a reconnect.
# Only a story that drops it a second time can show that, so at least one must be saved.
[ "$(grep -c '"action":"dropChange"' "$out"/new/drop-*.json | grep -c ':[2-9]')" -gt 0 ] ||
  { echo "no drop story drops its change again after a reconnect" >&2; exit 1; }

# The flag must let progress pass what waits behind the held change too, and more than once. A line
# of a story is one state, so these find a progress message with two changes on the way, and a story
# with two such moments.
grep -q '"action":"sendProgress".*"Change".*"Change"' "$out"/new/overtake-*.json ||
  { echo "no overtake story has progress pass a change behind the held one" >&2; exit 1; }
[ "$(grep -c '"action":"sendProgress".*"Change"' "$out"/new/overtake-*.json | grep -c ':[2-9]')" -gt 0 ] ||
  { echo "no overtake story overtakes twice" >&2; exit 1; }

if [ "$mode" = write ]; then
  mkdir -p stories
  rm -f stories/*.json
  cp "$out"/new/*.json stories/
  echo "wrote specs/stories/"
elif diff -rq stories "$out/new" >"$out/diff" 2>&1; then
  printf '%-7s %-12s %s\n' ok stories "the saved stories are what the model gives"
else
  sed "s|$out/new|fresh|g" "$out/diff" >&2
  echo "specs/stories/ is not what the model gives. If the model changed on purpose: specs/stories.sh write" >&2
  exit 1
fi
