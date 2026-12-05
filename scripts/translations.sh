#!/usr/bin/env bash
set -euo pipefail

dest="web/vendor/translations"

tree_hash() {
  (cd "$dest" && find . -type f ! -name TRANSLATIONS_VERSION -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256) | shasum -a 256 | cut -d' ' -f1
}

case "${1:-}" in
vendor)
  src="${2:-../translations}"
  ref="${TRANSLATIONS_REF:-HEAD}"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  if commit="$(git -C "$src" rev-parse --verify -q "$ref^{commit}")"; then
    git -C "$src" archive "$commit" locales | tar -x -C "$tmp"
  else
    commit="uncommitted"
    cp -R "$src/locales" "$tmp/locales"
  fi
  rm -rf "$dest"
  mkdir -p "$dest/locales"
  cp "$tmp/locales/meta.json" "$dest/locales/meta.json"
  for d in "$tmp"/locales/*/; do
    loc="$(basename "$d")"
    mkdir -p "$dest/locales/$loc"
    find "$d" -maxdepth 1 -name '*.json' ! -name '*.notes.json' -exec cp {} "$dest/locales/$loc/" \;
  done
  bun -e '
    const [dir, out] = process.argv.slice(1)
    const all = {}
    const glob = new Bun.Glob("*.json")
    for (const loc of [...new Bun.Glob("*").scanSync({ cwd: dir, onlyFiles: false })].toSorted()) {
      if (loc.endsWith(".json")) continue
      const msgs = {}
      for (const f of [...glob.scanSync(`${dir}/${loc}`)].toSorted()) {
        const ns = f.slice(0, -5)
        for (const [k, v] of Object.entries(await Bun.file(`${dir}/${loc}/${f}`).json())) msgs[`${ns}.${k}`] = v
      }
      all[loc] = msgs
    }
    await Bun.write(out, JSON.stringify(all, null, 2) + "\n")
  ' "$dest/locales" "$dest/messages.json"
  printf 'commit %s\ntree %s\n' "$commit" "$(tree_hash)" > "$dest/TRANSLATIONS_VERSION"
  echo "vendored translations $commit"
  ;;
check)
  want="$(sed -n 's/^tree //p' "$dest/TRANSLATIONS_VERSION")"
  got="$(tree_hash)"
  if [ "$want" != "$got" ]; then
    echo "$dest differs from TRANSLATIONS_VERSION (want $want, got $got); run make translations" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: scripts/translations.sh vendor [translations-dir] | check" >&2
  exit 2
  ;;
esac
