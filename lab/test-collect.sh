#!/usr/bin/env bash
# Check lab/collect.sh. lab/test.sh sources this and lends it "fail", "said", T and ROOT.
#
# It exists so that no file grows too long. If it were wrong, a home path could be published, or half
# a run could look whole.
# shellcheck disable=SC2154 # the variables are those of lab/test.sh

# What lab/collect.sh takes and refuses. No server is needed. What must be refused is put together
# here, so that this file does not hold it: scripts/check-text.sh would refuse it too.
raw=$T/raw
whole=(want.json a/minus.jsonl a/saved/result.json b/minus.jsonl b/observation.jsonl b/metrics.jsonl
  b/apiserver-1.log b/apiserver-2.log)
fresh() {
  rm -rf "$raw" "$T/got" "$T/got.partial"
  mkdir -p "$raw/a/saved" "$raw/b"
  for file in "${whole[@]}"; do echo "nothing to hide" >"$raw/$file"; done
}
collect() { "$ROOT/lab/collect.sh" "$raw" "$T/got" >"$T/out" 2>&1; }
fresh
collect || { cat "$T/out" >&2; fail "collect refused a clean folder"; }
[ -f "$T/got/want.json" ] || fail "collect did not keep want.json"
for file in "${whole[@]:1}"; do
  [ "$(gzip -dc "$T/got/$file.gz")" = "nothing to hide" ] || fail "collect did not keep $file, gzipped"
done
! collect || fail "collect wrote over a folder that was there"
said "already there"
# refuses TEXT: the folder is not taken, for this reason, and nothing that looks collected is left.
refuses() {
  ! collect || fail "collect took a folder that it must refuse: $1"
  said "$1"
  { [ ! -e "$T/got" ] && [ ! -e "$T/got.partial" ]; } || fail "collect refused and still left a folder: $1"
}
planted() { # FILE WHAT TEXT
  fresh
  printf 'first\n%s\n' "$3" >"$raw/$1"
  refuses "$1:2: $2"
  ! grep -qF -- "$3" "$T/out" || fail "collect printed what it must keep to itself"
}
planted b/apiserver-2.log "home folder path" "$(printf 'open /%s/someone/x' Users)"
planted a/saved/result.json "home folder path" "$(printf '"/%s/someone/x"' home)"
planted b/metrics.jsonl "email address" "$(printf 'someone%sexample.org' @)"
planted want.json "token or private key" "$(printf 'BEGIN %s KEY' PRIVATE)"
fresh
gzip -n "$raw/b/apiserver-1.log"
cp "$raw/b/apiserver-1.log.gz" "$raw/b/apiserver-1.log"
refuses "b/apiserver-1.log.gz is zipped"
fresh
ln -s /nowhere "$raw/b/extra"
refuses "b/extra is neither a file nor a folder"
for file in "${whole[@]}"; do
  fresh
  rm "$raw/$file"
  refuses "$file is missing"
done

# A collecting that fails half way, here at the gzip, leaves no folder that looks whole.
mkdir -p "$T/no-gzip"
printf '#!/bin/sh\nexit 1\n' >"$T/no-gzip/gzip"
chmod +x "$T/no-gzip/gzip"
fresh
! PATH="$T/no-gzip:$PATH" collect || fail "collect passed although gzip failed"
[ ! -e "$T/got" ] || fail "collect failed half way and left a folder that looks whole"
