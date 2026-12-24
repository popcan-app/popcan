#!/usr/bin/env bash
set -euo pipefail

dest="internal/scripthost/runner/bundle"

tree_hash() {
  (cd "$dest" && find . -type f ! -name AGENTS_VERSION -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256) | shasum -a 256 | cut -d' ' -f1
}

case "${1:-}" in
vendor)
  src="${2:-../agents}"
  ref="${AGENTS_REF:-HEAD}"
  commit="$(git -C "$src" rev-parse --verify "$ref^{commit}")"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  git -C "$src" archive "$commit" | tar -x -C "$tmp"
  want="$(sed -n 's/^bun = "\(.*\)"$/\1/p' "$tmp/mise.toml")"
  have="$(bun --version)"
  if [ "$want" != "$have" ]; then
    echo "agents builds with bun $want, this is $have; pin the same version in both mise.toml files" >&2
    exit 1
  fi
  (cd "$tmp" && bun install --frozen-lockfile --ignore-scripts && bun run build) >&2
  rm -rf "$dest"
  mkdir -p "$dest"
  cp "$tmp/packages/runner/dist/runner.js" "$tmp/packages/supervisor/dist/supervisor.js" "$tmp/packages/supervisor/dist/bundler.js" "$dest/"
  bun scripts/agents-notices.ts "$tmp" > "$dest/THIRD-PARTY.txt"
  printf 'commit %s\ntree %s\n' "$commit" "$(tree_hash)" > "$dest/AGENTS_VERSION"
  echo "vendored agents $commit"
  ;;
check)
  want="$(sed -n 's/^tree //p' "$dest/AGENTS_VERSION")"
  got="$(tree_hash)"
  if [ -z "$want" ] || [ "$want" != "$got" ]; then
    echo "$dest does not match its AGENTS_VERSION; change it in popcan-app/agents and run make agents" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: $0 vendor [agents checkout] | check" >&2
  exit 2
  ;;
esac
