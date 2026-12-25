#!/usr/bin/env bash
set -euo pipefail

dest="web/vendor/label"
packages=(tokens ui can brand)

tree_hash() {
  (cd "$dest" && find . -type f ! -name LABEL_VERSION -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256) | shasum -a 256 | cut -d' ' -f1
}

case "${1:-}" in
vendor)
  src="${2:-../label}"
  ref="${LABEL_REF:-HEAD}"
  commit="$(git -C "$src" rev-parse "$ref")"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  git -C "$src" archive "$commit" "${packages[@]/#/packages/}" apps/storybook/src/pages | tar -x -C "$tmp"
  rm -rf "$dest"
  mkdir -p "$dest"
  for p in "${packages[@]}"; do
    cp -R "$tmp/packages/$p" "$dest/$p"
  done
  find "$dest" \( -name '*.test.ts' -o -name '*.test.tsx' -o -name '*.stories.tsx' -o -name '*.mdx' -o -name tsconfig.json \) -delete
  find "$dest" -type d -empty -delete
  for p in "${packages[@]}"; do
    bun -e '
      const f = process.argv[1]
      const j = await Bun.file(f).json()
      delete j.devDependencies
      await Bun.write(f, JSON.stringify(j, null, 2) + "\n")
    ' "$dest/$p/package.json"
  done
  bun scripts/pages-manifest.ts "$tmp/apps/storybook/src/pages" "$dest/pages.json"
  printf 'commit %s\ntree %s\n' "$commit" "$(tree_hash)" > "$dest/LABEL_VERSION"
  echo "vendored label $commit"
  ;;
check)
  want="$(sed -n 's/^tree //p' "$dest/LABEL_VERSION")"
  got="$(tree_hash)"
  if [ "$want" != "$got" ]; then
    echo "vendor/label differs from LABEL_VERSION (want $want, got $got); run make label" >&2
    exit 1
  fi
  if [ -n "$(git ls-files --others --exclude-standard -- "$dest" 2>/dev/null)" ]; then
    echo "vendor/label has untracked files" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: scripts/label.sh vendor [label-dir] | check" >&2
  exit 2
  ;;
esac
