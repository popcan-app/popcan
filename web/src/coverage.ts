export interface Row {
  page: string
  item: string
  route: string
  api: string
  status: string
}

export const STATUSES = ["done", "partial", "planned", "todo-external", "dropped"] as const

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
