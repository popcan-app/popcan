#!/usr/bin/env bash
# Fuzzes one shard of the targets within a fixed total time (nightly CI).
#
#   scripts/fuzz-shard.sh <shard> <shards> <minutes>
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/.."

[ $# -eq 3 ] || { echo "usage: $0 <shard> <shards> <minutes>" >&2; exit 2; }
shard="$1" shards="$2" deadline=$((SECONDS + $3 * 60))

list="$(bash scripts/fuzz.sh list)"
mine="$(awk -v i="$shard" -v n="$shards" 'NF && (NR - 1) % n == i - 1' <<<"$list")"
[ -n "$mine" ] || { echo "no targets in shard $shard/$shards" >&2; exit 1; }
left="$(wc -l <<<"$mine")"
failed=()
while read -r pkg target; do
  secs=$(((deadline - SECONDS) / left - 15))
  secs=$((secs > 300 ? 300 : secs < 10 ? 10 : secs))
  echo "== $pkg $target (${secs}s, $left left)" >&2
  bash scripts/fuzz.sh "$pkg" "$target" "$secs" </dev/null || failed+=("$pkg $target")
  left=$((left - 1))
done <<<"$mine"
if [ ${#failed[@]} -gt 0 ]; then
  printf 'failed: %s\n' "${failed[@]}" >&2
  exit 1
fi
