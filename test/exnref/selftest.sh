#!/usr/bin/env bash
# Self-test of check.mjs (TP-8b): the good case passes, every bad case fails.
# Needs wasm-tools and node on PATH.
set -euo pipefail
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
status=0
for wat in cases/*.wat; do
  name=$(basename "$wat" .wat)
  wasm-tools parse "$wat" -o "$tmp/$name.wasm"
  wasm-tools print "$tmp/$name.wasm" -o "$tmp/$name.printed.wat"
  if node check.mjs "$tmp/$name.printed.wat" >"$tmp/$name.log" 2>&1; then got=pass; else got=fail; fi
  case "$name" in good*) want=pass ;; *) want=fail ;; esac
  echo "$name: $got (want $want)"
  if [ "$got" != "$want" ]; then status=1; cat "$tmp/$name.log"; fi
done
exit $status
