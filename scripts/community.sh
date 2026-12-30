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
  trap 'rm -rf "$tmp" "$tmp.list"' EXIT
  git -C "$src" ls-tree -r -z --full-tree "$commit" -- packs LICENSE NOTICE > "$tmp.list"
  while IFS= read -r -d '' line; do
    path="${line#*$'\t'}"
    read -r mode _ object <<<"${line%%$'\t'*}"
    case "$mode" in
      100644 | 100755) ;;
      *) echo "community has $path, which is no plain file" >&2; exit 1 ;;
    esac
    mkdir -p "$tmp/$(dirname "$path")"
    git -C "$src" cat-file blob "$object" > "$tmp/$path"
  done < "$tmp.list"
  if [ ! -f "$tmp/LICENSE" ] || [ -z "$(find "$tmp/packs" -mindepth 2 -maxdepth 2 -name pack.yaml 2>/dev/null)" ]; then
    echo "commit $commit of community has no packs or no licence" >&2
    exit 1
  fi
  rm -rf "$dest"
  mkdir -p "$dest"
  cp -R "$tmp/." "$dest/"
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
testdata)
  to="${2:-../community}"
  [ -f "$to/scripts/bad.sh" ] || { echo "$to is no copy of community" >&2; exit 1; }
  rm -rf "$to"/testdata/{bad,bad-run,example,good}
  mkdir -p "$to/testdata" "$to/schema"
  cp -R internal/packs/packfile/testdata/{bad,example} internal/packs/check/testdata/{bad-run,good} "$to/testdata/"
  for dir in internal/packs/check/testdata/bad/*; do
    [ ! -e "$to/testdata/bad/$(basename "$dir")" ] || { echo "two refusals have the name $(basename "$dir")" >&2; exit 1; }
    cp -R "$dir" "$to/testdata/bad/"
  done
  cp internal/packs/packfile/testdata/pack.schema.json "$to/schema/"
  ;;
*)
  echo "usage: scripts/community.sh vendor [community-dir] | testdata [community-dir] | check" >&2
  exit 2
  ;;
esac
