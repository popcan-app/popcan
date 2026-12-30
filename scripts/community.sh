#!/usr/bin/env bash
set -euo pipefail

dest="internal/packs/first/community"

tree_hash() {
  (cd "$dest" && find . -type f ! -name COMMUNITY_VERSION -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256) | shasum -a 256 | cut -d' ' -f1
}

case "${1:-}" in
vendor)
  src="${2:-../community}"
  ref="${COMMUNITY_REF:-HEAD}"
  commit="$(git -C "$src" rev-parse --verify "$ref^{commit}")"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  parts=(packs LICENSE)
  if git -C "$src" cat-file -e "$commit:NOTICE" 2>/dev/null; then parts+=(NOTICE); fi
  git -C "$src" archive "$commit" "${parts[@]}" | tar -x -C "$tmp"
  if [ -n "$(find "$tmp" ! -type f ! -type d)" ]; then
    echo "community has links, which packs may not have" >&2
    exit 1
  fi
  rm -rf "$dest"
  mkdir -p "$dest"
  cp -R "${parts[@]/#/$tmp/}" "$dest/"
  find "$dest" -type f -exec chmod 644 {} +
  printf 'commit %s\ntree %s\n' "$commit" "$(tree_hash)" > "$dest/COMMUNITY_VERSION"
  echo "vendored community $commit"
  ;;
check)
  want="$(sed -n 's/^tree //p' "$dest/COMMUNITY_VERSION")"
  if [ "$want" = none ]; then
    got=none
    [ -z "$(find "$dest" -type f ! -name COMMUNITY_VERSION)" ] || got="$(tree_hash)"
  else
    got="$(tree_hash)"
  fi
  if [ "$want" != "$got" ]; then
    echo "the copy of community differs from COMMUNITY_VERSION (want $want, got $got); run scripts/community.sh vendor" >&2
    exit 1
  fi
  if [ -n "$(git ls-files --others --exclude-standard -- "$dest" 2>/dev/null)" ]; then
    echo "the copy of community has untracked files" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: scripts/community.sh vendor [community-dir] | check" >&2
  exit 2
  ;;
esac
