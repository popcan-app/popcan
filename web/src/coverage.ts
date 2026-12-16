export interface PageManifest {
  file: string
  title: string
  stories: string[]
  controls: string[]
}

export interface Row {
  page: string
  item: string
  route: string
  api: string
  status: string
}

export const STATUSES = ["done", "partial", "planned", "todo-external", "dropped"] as const

export function expectedItems(pages: readonly PageManifest[]): { page: string; item: string }[] {
  const out: { page: string; item: string }[] = []
  for (const p of pages) {
    for (const s of p.stories) out.push({ page: p.title, item: `story: ${s}` })
    for (const c of p.controls) out.push({ page: p.title, item: `control: ${c}` })
  }
  return out
}

function cells(line: string): string[] {
  return line
    .slice(1, line.endsWith("|") ? -1 : undefined)
    .split("|")
    .map((c) => c.trim().replaceAll("\\|", "|"))
}

export function parseCoverage(md: string): Row[] {
  const rows: Row[] = []
  let page = ""
  for (const line of md.split("\n")) {
    if (line.startsWith("## ")) {
      page = line.slice(3).trim()
      continue
    }
    if (!page || !line.startsWith("| ") || line.startsWith("| Item") || line.startsWith("|---")) continue
    const [item = "", route = "", api = "", status = ""] = cells(line)
    rows.push({
      page,
      item: item.replaceAll("`", ""),
      route: route.replaceAll("`", ""),
      api: api.replaceAll("`", ""),
      status,
    })
  }
  return rows
}

const esc = (s: string) => s.replaceAll("|", "\\|")

export const PANEL_ONLY = "panel: "

export function renderCoverage(pages: readonly PageManifest[], existing: readonly Row[], header: string): string {
  const byKey = new Map(existing.map((r) => [`${r.page}\u0000${r.item}`, r]))
  const lines = [header.trimEnd(), ""]
  for (const p of pages) {
    lines.push(`## ${p.title}`, "", "| Item | Route | API | Status |", "|---|---|---|---|")
    const expected = new Set<string>()
    for (const { item } of expectedItems([p])) {
      expected.add(item)
      const r = byKey.get(`${p.title}\u0000${item}`)
      lines.push(`| ${esc(item)} | ${esc(r?.route ?? "")} | ${esc(r?.api ?? "")} | ${r?.status ?? "planned"} |`)
    }
    for (const r of existing) {
      if (r.page !== p.title || expected.has(r.item) || !r.item.startsWith(PANEL_ONLY)) continue
      lines.push(`| ${esc(r.item)} | ${esc(r.route)} | ${esc(r.api)} | ${r.status} |`)
    }
    lines.push("")
  }
  return lines.join("\n")
}
