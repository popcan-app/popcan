#!/usr/bin/env bash
# Proves that the race detector still works with the flags it is given: two tests that race on
# purpose have to fail, one in our code and one in what the SQLite driver reads.
#
#   scripts/race-proof.sh [go test flags]
set -euo pipefail
cd "$(dirname "$0")/.."

if out="$("${GO:-go}" test -race "$@" -tags racy -count=1 -run '^TestDetector' ./internal/store 2>&1)"; then
  echo "race-proof: the detector missed both races" >&2
  exit 1
fi
found="$(grep -c 'race detected during execution of test' <<<"$out" || true)"
if [ "$found" -ne 2 ]; then
  printf '%s\nrace-proof: %s of 2 races found\n' "$out" "$found" >&2
  exit 1
fi
