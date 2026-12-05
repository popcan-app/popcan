const dir = process.argv[2]
const out = process.argv[3]
if (!dir || !out) throw new Error("usage: pages-manifest.ts <pages-dir> <out.json>")

const byString = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)

interface Page {
  file: string
  title: string
  stories: string[]
  controls: string[]
}

function tagEnd(src: string, open: number): number {
  let depth = 0
  let quote = ""
  for (let i = open + 1; i < src.length; i++) {
    const c = src[i]
    if (quote) {
      if (c === quote) quote = ""
    } else if (c === '"' || c === "'" || c === "`") {
      quote = c
    } else if (c === "{") {
      depth++
    } else if (c === "}") {
      depth--
    } else if (c === ">" && depth === 0) {
      return i
    }
  }
  return -1
}

function controlsOf(src: string): string[] {
  const found = new Set<string>()
  const re = /\b(on[A-Z][A-Za-z]*)=\{/g
  for (let m = re.exec(src); m; m = re.exec(src)) {
    const at = m.index
    const open = src.lastIndexOf("<", at)
    if (open < 0) continue
    const tag = /^<([A-Z][A-Za-z.]*|[a-z]+)/.exec(src.slice(open))?.[1]
    if (!tag) continue
    const end = tagEnd(src, open)
    const head = src.slice(open, end < 0 ? at : end)
    let name = /\b(?:label|title|aria-label|skill|name)="([^"]{1,60})"/.exec(head)?.[1]
    if (!name && end > 0 && src[end - 1] !== "/") {
      const text = /^>\s*([^<{}\n][^<{}]{0,60}?)\s*</.exec(src.slice(end))?.[1]
      if (text) name = text.trim()
    }
    found.add(`${tag}.${m[1]}${name ? `: ${name}` : ""}`)
  }
  return [...found].toSorted(byString)
}

const pages: Page[] = []
const glob = new Bun.Glob("*.stories.tsx")
for (const file of [...glob.scanSync(dir)].toSorted(byString)) {
  const src = await Bun.file(`${dir}/${file}`).text()
  const title = /title:\s*"(Pages\/[^"]+)"/.exec(src)?.[1]
  if (!title) continue
  const stories = [...src.matchAll(/^export const ([A-Z][A-Za-z0-9]*)\s*:\s*Story/gm)].map((m) => m[1] ?? "")
  pages.push({ file, title, stories, controls: controlsOf(src) })
}
await Bun.write(out, JSON.stringify(pages, null, 2) + "\n")
