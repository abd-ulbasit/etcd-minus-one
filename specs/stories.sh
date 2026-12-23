#!/usr/bin/env bash
# Save some of the model's stories as files, so that a Go test can play them against the real minus.
# If these files were wrong or stale, the replay could pass while the code and the model disagree.
# Usage: specs/stories.sh          make them again and compare with specs/stories/
#        specs/stories.sh write    replace specs/stories/
# Needs: Node 22 or newer. No Java and no download: quint's "typescript" backend needs neither.
set -euo pipefail
cd "$(dirname "$0")"

# A seed picks one story, the same one every time. These were picked to differ from each other and,
# for drop, to be stories our flag can play (see "tidy" below). If the model changes, pick again.
DROP_SEEDS=(1 7 8 11 27 30)
INTACT_SEEDS=(1 3 12)

mode=${1:-compare}
case $mode in compare | write) ;; *) echo "usage: specs/stories.sh [write]" >&2; exit 2 ;; esac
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
if (main === 'drop') {
  // Which change each such step dealt with, as key@revision.
  const dealt = (action) => states.filter((s) => s.action === action).map((s) => `${s.k}@${s.sent[s.k]}`);
  const dropped = [...new Set(dealt('dropChange'))];
  const bad = (why) => { console.error(`drop seed ${seed}: ${why}`); process.exit(1); };
  if (dropped.length !== 1) bad(`drops ${dropped.length} different changes, must drop exactly one`);
  if (dealt('sendChange').includes(dropped[0])) bad(`sends the dropped change ${dropped[0]}`);
}
const lines = states.map((s) => JSON.stringify(s)).join(',\n');
console.log(`{"main":"${main}","seed":${Number(seed)},"states":[\n${lines}\n]}`);
JS
}

# make_story MODULE INVARIANT SEED [SAMPLES]: prints a story in which the model checker breaks INVARIANT.
make_story() {
  rm -f "$out/raw.json"
  npx --no-install quint run watch.qnt --main="$1" --invariant="$2" --mbt --backend=typescript \
    --seed="$3" --max-samples="${4:-20000}" --out-itf="$out/raw.json" >"$out/log" 2>&1 || true
  # Without a violation the story does not reach the case it is saved for.
  grep -q '\[violation\]' "$out/log" || { cat "$out/log" >&2; echo "$1 seed $3: $2 was not broken" >&2; exit 1; }
  tidy "$out/raw.json" "$1" "$3"
}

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
# intact cannot break the promise, so a few samples are enough to get no violation.
refused "copyIsTrue was not broken" intact copyIsTrue 1 100

# For drop the promise itself fails. For intact it cannot, so ask for the model's interesting case.
for seed in "${DROP_SEEDS[@]}"; do make_story drop copyIsTrue "$seed" >"$out/new/drop-$seed.json"; done
for seed in "${INTACT_SEEDS[@]}"; do make_story intact neverAllHappened "$seed" >"$out/new/intact-$seed.json"; done

# A minus that hides the change from the first watch only would let it through after a reconnect.
# Only a story that drops it a second time can show that, so at least one must be saved.
[ "$(grep -c '"action":"dropChange"' "$out"/new/drop-*.json | grep -c ':[2-9]')" -gt 0 ] ||
  { echo "no drop story drops its change again after a reconnect" >&2; exit 1; }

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
